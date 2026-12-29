package main

import (
	"bufio"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// show: shown at the next pass unless held; it wins over a pending toggle
func TestShowCommand(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		visible, toggle, held bool
		wantVisible           bool
		wantShows, wantHides  int
	}{
		{name: "hidden", wantVisible: true, wantShows: 1},
		{name: "shown", visible: true, wantVisible: true},
		{name: "hidden, held", held: true},
		{name: "shown, a hide pending", visible: true, toggle: true, wantVisible: true},
		{name: "hidden, a show pending", toggle: true, wantVisible: true, wantShows: 1},
	} {
		l := newTestLoop(t)
		l.app.visible, l.app.shown = tc.visible, tc.visible
		l.app.togglePending = tc.toggle
		if tc.held {
			l.app.holds = 1
		}
		l.app.requestShow()
		l.app.applyToggle()
		if l.app.visible != tc.wantVisible || l.win.shows != tc.wantShows || l.win.hides != tc.wantHides {
			t.Errorf("%s: visible %v, shows %d, hides %d; want %v, %d, %d", tc.name,
				l.app.visible, l.win.shows, l.win.hides, tc.wantVisible, tc.wantShows, tc.wantHides)
		}
		if l.app.showPending || l.app.togglePending {
			t.Errorf("%s: a request left pending", tc.name)
		}
	}
}

func TestShowReply(t *testing.T) {
	app := &App{visible: true, wake: make(chan struct{}, 1), inputWake: make(chan struct{}, 1)}
	serveApp(t, app)
	if _, got := ask(t, "show"); got != "ok" {
		t.Errorf("show: reply %q, want ok", got)
	}
	if !app.showPending {
		t.Error("show did not ask for a show")
	}
}

// The window holds the keyboard; when the keyboard restarts (its server
// stops and a new one starts) the hold is taken again; on close the
// keyboard shows again, as it was shown when the window opened
func TestKeyboardHoldTakenAgain(t *testing.T) {
	l := startThreaded(t, nil)
	s := serveApp(t, l.app)
	h := startKeyboardHold(holdRetry)
	if !h.wasShown || !h.Held() || l.app.state() != "held" {
		t.Fatalf("after the start: was shown %v, held %v, state %q", h.wasShown, h.Held(), l.app.state())
	}
	// a restart: the old server ends its holds, a new one listens
	s.Stop()
	if !waitFor(func() bool { return !h.Held() }) {
		t.Fatal("hold still on after the keyboard stopped")
	}
	s2 := NewIPCServer(s.onCommand)
	if err := s2.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Stop)
	if !waitFor(func() bool { return h.Held() && l.app.state() == "held" }) {
		t.Fatalf("hold not taken again: held %v, state %q", h.Held(), l.app.state())
	}
	start := time.Now()
	h.Close()
	if d := time.Since(start); d > time.Second {
		t.Errorf("Close took %v", d)
	}
	if !waitFor(func() bool { return l.app.state() == "shown" }) {
		t.Errorf("state %q after Close, want shown again", l.app.state())
	}
}

// A keyboard hidden when the window opened stays hidden after it closes
func TestKeyboardHoldStaysHidden(t *testing.T) {
	l := startThreaded(t, func(app *App) { app.visible, app.shown = false, false })
	serveApp(t, l.app)
	h := startKeyboardHold(20 * time.Millisecond)
	if h.wasShown || !h.Held() {
		t.Fatalf("was shown %v, held %v", h.wasShown, h.Held())
	}
	h.Close()
	time.Sleep(100 * time.Millisecond)
	if st := l.app.state(); st != "hidden" {
		t.Errorf("state %q after Close, want hidden", st)
	}
	if s, _, _ := l.win.counts(); s != 0 {
		t.Errorf("shown %d times", s)
	}
}

// No keyboard running: nothing to hold, the window opens anyway; a keyboard
// started while it is open is held
func TestKeyboardHoldNoKeyboard(t *testing.T) {
	useTempSocket(t)
	start := time.Now()
	h := startKeyboardHold(20 * time.Millisecond)
	if d := time.Since(start); d > time.Second {
		t.Errorf("start took %v with no keyboard", d)
	}
	if h.wasShown || h.Held() {
		t.Errorf("no keyboard: was shown %v, held %v", h.wasShown, h.Held())
	}
	l := startThreaded(t, nil)
	s := NewIPCServer(func(cmd string, conn net.Conn) { l.app.ipcCommand(cmd, conn) })
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	if !waitFor(func() bool { return h.Held() }) {
		t.Error("a keyboard started later was not held")
	}
	h.Close()
	if !waitFor(func() bool { return l.app.state() != "held" }) {
		t.Error("still held after Close")
	}
}

func TestSettingsLock(t *testing.T) {
	useTempSocket(t)
	f, err := settingsLock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settingsLock(); !errors.Is(err, errSettingsOpen) {
		t.Errorf("second lock: %v, want already open", err)
	}
	_ = f.Close()
	f2, err := settingsLock()
	if err != nil {
		t.Errorf("lock after the first closed: %v", err)
	} else {
		_ = f2.Close()
	}
}

// fakeKeyboard listens on the socket; each connection's first line and the
// lines after it are recorded, answer(cmd) is the reply ("" for none)
type fakeKeyboard struct {
	mu    sync.Mutex
	lines [][]string // per connection
}

func startFakeKeyboard(t *testing.T, answer func(cmd string) string) *fakeKeyboard {
	t.Helper()
	useTempSocket(t)
	l, err := net.Listen("unix", sockPath) //nolint:noctx // test listener
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	f := &fakeKeyboard{}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				f.mu.Lock()
				f.lines = append(f.lines, nil)
				i := len(f.lines) - 1
				f.mu.Unlock()
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if line != "" {
						cmd := strings.TrimSpace(line)
						f.mu.Lock()
						f.lines[i] = append(f.lines[i], cmd)
						f.mu.Unlock()
						if a := answer(cmd); a != "" {
							_, _ = conn.Write([]byte(a + "\n"))
						}
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return f
}

func (f *fakeKeyboard) conns() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, len(f.lines))
	for i, l := range f.lines {
		out[i] = slices.Clone(l)
	}
	return out
}

// The show goes down the hold, after which the keyboard drops the hold:
// no second connection that could reach the keyboard before the hold ends
func TestCloseSendsShowOnTheHold(t *testing.T) {
	f := startFakeKeyboard(t, func(cmd string) string {
		switch cmd {
		case "state":
			return "shown"
		case "hold":
			return "ok"
		}
		return ""
	})
	h := startKeyboardHold(holdRetry)
	if !h.Held() {
		t.Fatal("not held")
	}
	h.Close()
	h.Close() // twice: once
	if !waitFor(func() bool {
		c := f.conns()
		return len(c) == 2 && slices.Equal(c[1], []string{"hold", "show"})
	}) {
		t.Errorf("connections %q, want [state] then [hold show]", f.conns())
	}
	time.Sleep(50 * time.Millisecond)
	if c := f.conns(); len(c) != 2 {
		t.Errorf("connections %q: a show sent apart from the hold", c)
	}
}

// The keyboard side: a show line on a hold shows the keyboard once the hold
// is gone
func TestHoldShowLine(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	conn, got := ask(t, "hold")
	if got != "ok" {
		t.Fatalf("hold: %q", got)
	}
	if _, err := conn.Write([]byte("show\n")); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if !waitFor(func() bool { return l.app.state() == "shown" }) {
		t.Errorf("state %q after hold + show, want shown", l.app.state())
	}
	// a hold closed with no show line leaves it hidden
	conn, _ = ask(t, "hold")
	_ = conn.Close()
	if !waitFor(func() bool { return l.app.state() == "hidden" }) {
		t.Fatalf("state %q after a plain hold", l.app.state())
	}
	time.Sleep(50 * time.Millisecond)
	if st := l.app.state(); st != "hidden" {
		t.Errorf("state %q after a hold with no show line", st)
	}
}

// A keyboard that answers the hold with an error is not held
func TestKeyboardHoldRefused(t *testing.T) {
	startFakeKeyboard(t, func(cmd string) string {
		if cmd == "hold" {
			return "error: timeout"
		}
		return "shown"
	})
	h := startKeyboardHold(holdRetry)
	defer h.Close()
	if h.Held() {
		t.Error("held after an error reply")
	}
}

// Close while the connect is still going: it returns, and the hold that
// connect would make is never taken
func TestCloseDuringDial(t *testing.T) {
	f := startFakeKeyboard(t, func(cmd string) string {
		if cmd == "hold" {
			return "ok"
		}
		return "hidden"
	})
	orig := dialKeyboard
	t.Cleanup(func() { dialKeyboard = orig })
	h := startKeyboardHold(holdRetry)
	if !h.Held() {
		t.Fatal("not held")
	}
	gate, entered := make(chan struct{}), make(chan struct{}, 1)
	dialKeyboard = func(d time.Duration) (net.Conn, error) {
		entered <- struct{}{}
		<-gate
		return orig(d)
	}
	h.mu.Lock()
	_ = h.conn.Close() // the keyboard restarts: the next hold dials through the gate
	h.mu.Unlock()
	<-entered
	closed := make(chan struct{})
	go func() { h.Close(); close(closed) }()
	time.Sleep(20 * time.Millisecond)
	close(gate)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close hung on a hold taken after it")
	}
	time.Sleep(100 * time.Millisecond) // a late hold is recorded in the background
	if len(f.conns()) < 2 {
		t.Fatalf("connections %q, want the first hold and the one after the restart", f.conns())
	}
	for _, c := range f.conns()[2:] {
		if len(c) > 0 && c[0] == "hold" {
			t.Errorf("a hold sent after Close: %q", f.conns())
		}
	}
}

// restartingKeyboard answers like the keyboard: a hold stays open until a
// restart, which ends every hold after drop and listens again after back
// (never when back < 0)
type restartingKeyboard struct {
	t          *testing.T
	reply      string // to restart
	drop, back time.Duration

	mu       sync.Mutex
	ln       net.Listener
	holds    []net.Conn
	restarts int
	holdsOK  []time.Time // when each hold got its ok
	dropped  time.Time
	shows    []string // "hold" for a show down a hold, "conn" for one on its own
}

func startRestartingKeyboard(t *testing.T, reply string, drop, back time.Duration) *restartingKeyboard {
	t.Helper()
	useTempSocket(t)
	k := &restartingKeyboard{t: t, reply: reply, drop: drop, back: back}
	k.listen()
	t.Cleanup(func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.ln != nil {
			_ = k.ln.Close()
		}
		for _, c := range k.holds {
			_ = c.Close()
		}
	})
	return k
}

func (k *restartingKeyboard) listen() {
	ln, err := net.Listen("unix", sockPath) //nolint:noctx // test listener
	if err != nil {
		k.t.Error(err)
		return
	}
	k.mu.Lock()
	k.ln = ln
	k.mu.Unlock()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go k.serve(conn)
		}
	}()
}

func (k *restartingKeyboard) serve(conn net.Conn) {
	r := bufio.NewReader(conn)
	held := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return
		}
		switch strings.TrimSpace(line) {
		case "state":
			_, _ = conn.Write([]byte("shown\n"))
		case "hold":
			k.mu.Lock()
			k.holds = append(k.holds, conn)
			k.holdsOK = append(k.holdsOK, time.Now())
			k.mu.Unlock()
			held = true
			_, _ = conn.Write([]byte("ok\n"))
		case "show":
			k.mu.Lock()
			if held {
				k.shows = append(k.shows, "hold")
			} else {
				k.shows = append(k.shows, "conn")
				_, _ = conn.Write([]byte("ok\n"))
			}
			k.mu.Unlock()
		case "restart":
			k.mu.Lock()
			k.restarts++
			k.mu.Unlock()
			_, _ = conn.Write([]byte(k.reply + "\n"))
			if k.reply == "ok" {
				go k.restart()
			}
		}
	}
}

func (k *restartingKeyboard) restart() {
	time.Sleep(k.drop)
	k.mu.Lock()
	_ = k.ln.Close()
	for _, c := range k.holds {
		_ = c.Close()
	}
	k.holds, k.dropped = nil, time.Now()
	k.mu.Unlock()
	if k.back >= 0 {
		time.Sleep(k.back)
		k.listen()
	}
}

func (k *restartingKeyboard) snapshot() (restarts, holds int, dropped time.Time, shows []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.restarts, len(k.holdsOK), k.dropped, slices.Clone(k.shows)
}

// A restart is over when the new keyboard is held, not while the old hold
// is still on after the keyboard said ok
func TestKeyboardRestart(t *testing.T) {
	k := startRestartingKeyboard(t, "ok", 300*time.Millisecond, 100*time.Millisecond)
	h := startKeyboardHold(20 * time.Millisecond)
	defer h.Close()
	notes := make(chan string, 2)
	h.Restart(func(n string) { notes <- n })
	if !h.Restarting() {
		t.Error("not restarting after Restart")
	}
	select {
	case n := <-notes:
		_, holds, dropped, _ := k.snapshot()
		if n != savedNote || dropped.IsZero() || holds != 2 {
			t.Errorf("note %q, dropped %v, %d holds; want Saved after the old hold went and a new one came", n, dropped, holds)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no note")
	}
	if h.Restarting() || !h.Held() {
		t.Errorf("after: restarting %v, held %v", h.Restarting(), h.Held())
	}
}

// note waits for a restart's note, at most 3 s
func note(t *testing.T, notes <-chan string) string {
	t.Helper()
	select {
	case n := <-notes:
		return n
	case <-time.After(3 * time.Second):
		t.Fatal("no note in 3 s")
		return ""
	}
}

func shortRestartWait(t *testing.T) {
	old := restartWait
	restartWait = 300 * time.Millisecond
	t.Cleanup(func() { restartWait = old })
}

func TestKeyboardRestartFails(t *testing.T) {
	shortRestartWait(t)
	startRestartingKeyboard(t, "error: cannot restart: no binary", 0, 0)
	h := startKeyboardHold(20 * time.Millisecond)
	defer h.Close()
	notes := make(chan string, 1)
	h.Restart(func(n string) { notes <- n })
	if n := note(t, notes); n != noRestartNote {
		t.Errorf("error reply: note %q", n)
	}
}

func TestKeyboardRestartNotBack(t *testing.T) {
	shortRestartWait(t)
	startRestartingKeyboard(t, "ok", 0, -1)
	h := startKeyboardHold(20 * time.Millisecond)
	notes := make(chan string, 1)
	h.Restart(func(n string) { notes <- n })
	if n := note(t, notes); n != notBackNote {
		t.Errorf("never back: note %q", n)
	}
	h.wasShown = false // no keyboard to show: Close does not wait for one
	h.Close()
}

// A Save during a restart runs one more restart after it, only one, and
// reports once
func TestKeyboardRestartAgain(t *testing.T) {
	k := startRestartingKeyboard(t, "ok", 100*time.Millisecond, 50*time.Millisecond)
	h := startKeyboardHold(20 * time.Millisecond)
	defer h.Close()
	notes := make(chan string, 4)
	report := func(n string) { notes <- n }
	h.Restart(report)
	h.Restart(report)
	h.Restart(report)
	if n := note(t, notes); n != savedNote {
		t.Errorf("note %q", n)
	}
	time.Sleep(200 * time.Millisecond)
	if r, _, _, _ := k.snapshot(); r != 2 || len(notes) != 0 {
		t.Errorf("%d restarts, %d more notes; want 2 and none", r, len(notes))
	}
}

// Close waits for a running restart, so the show reaches the new keyboard
// down its hold
func TestCloseWaitsForRestart(t *testing.T) {
	k := startRestartingKeyboard(t, "ok", 100*time.Millisecond, 100*time.Millisecond)
	h := startKeyboardHold(20 * time.Millisecond)
	h.Restart(func(string) {})
	h.Close()
	waitFor(func() bool { _, _, _, shows := k.snapshot(); return len(shows) > 0 })
	_, holds, _, shows := k.snapshot()
	if holds != 2 || !slices.Equal(shows, []string{"hold"}) {
		t.Errorf("%d holds, shows %v; want the show down the new keyboard's hold", holds, shows)
	}
}

// A close after a restart that was given up on (the keyboard slow to come
// back) keeps trying the show until the keyboard is back
func TestCloseShowRetries(t *testing.T) {
	old := restartWait
	restartWait = 100 * time.Millisecond
	t.Cleanup(func() { restartWait = old })
	k := startRestartingKeyboard(t, "ok", 0, 600*time.Millisecond)
	h := startKeyboardHold(20 * time.Millisecond)
	notes := make(chan string, 1)
	h.Restart(func(n string) { notes <- n })
	if n := note(t, notes); n != notBackNote || h.Held() {
		t.Fatalf("note %q, held %v; want the restart given up, the keyboard not back", n, h.Held())
	}
	h.Close()
	if _, _, _, shows := k.snapshot(); !slices.Equal(shows, []string{"conn"}) {
		t.Errorf("shows %v, want one on its own once the keyboard was back", shows)
	}
}

// Close waits for a restart with one more queued, then reports nothing: the
// window that would show the note is gone
func TestCloseQuietAfterRestarts(t *testing.T) {
	k := startRestartingKeyboard(t, "ok", 200*time.Millisecond, 100*time.Millisecond)
	h := startKeyboardHold(20 * time.Millisecond)
	var reports atomic.Int32
	report := func(string) { reports.Add(1) }
	h.Restart(report)
	h.Restart(report)
	h.Close()
	time.Sleep(100 * time.Millisecond)
	if r, _, _, _ := k.snapshot(); r != 2 || reports.Load() != 0 {
		t.Errorf("%d restarts, %d reports; want both restarts waited for and no report", r, reports.Load())
	}
}

// A close with no restart asked tries the show once: a keyboard that quit
// does not hold the window up
func TestCloseShowOnceWithoutRestart(t *testing.T) {
	useTempSocket(t)
	h := &keyboardHold{wasShown: true, ready: make(chan struct{}), done: make(chan struct{})}
	close(h.done)
	start := time.Now()
	h.Close()
	if d := time.Since(start); d > time.Second {
		t.Errorf("Close took %v with no keyboard and no restart", d)
	}
}

// A toggle while the settings window holds the keyboard brings that window to
// the front: it may be under a fullscreen program, where the pad cannot reach it
func TestToggleRaisesHolder(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	h := startKeyboardHold(holdRetry)
	t.Cleanup(h.Close)
	var raised atomic.Int32
	h.OnRaise(func() { raised.Add(1) })
	for want := int32(1); want <= 2; want++ {
		ask(t, "toggle")
		if !waitFor(func() bool { return raised.Load() == want }) {
			t.Fatalf("raised %d times after toggle %d", raised.Load(), want)
		}
	}
	if st := l.app.state(); st != "held" {
		t.Errorf("state %q after the toggles, want held", st)
	}
	h.OnRaise(nil)
	ask(t, "toggle")
	time.Sleep(50 * time.Millisecond)
	if !h.Held() || raised.Load() != 2 {
		t.Errorf("held %v, raised %d times with no OnRaise; want true, 2", h.Held(), raised.Load())
	}
	h.Close()
	if !waitFor(func() bool {
		l.app.lock.Lock()
		defer l.app.lock.Unlock()
		return len(l.app.holders) == 0
	}) {
		t.Error("a closed hold is still kept as a holder")
	}
}
