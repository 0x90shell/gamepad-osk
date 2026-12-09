package main

import (
	"bufio"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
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
	for _, c := range f.conns()[2:] {
		if len(c) > 0 && c[0] == "hold" {
			t.Errorf("a hold sent after Close: %q", f.conns())
		}
	}
}
