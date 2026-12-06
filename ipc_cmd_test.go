package main

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseCommand(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"toggle", "toggle"},
		{"toggle\n", "toggle"},
		{"hold\r\n", "hold"},
		{"state\n\n", "state"},
		{"\n", ""},
		{" state", " state"}, // only the line end goes
	} {
		if got := parseCommand([]byte(c.in)); got != c.want {
			t.Errorf("parseCommand(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// serveApp runs an IPC server for app on a temp socket.
func serveApp(t *testing.T, app *App) *IPCServer {
	t.Helper()
	useTempSocket(t)
	s := NewIPCServer(func(cmd string, conn net.Conn) { app.ipcCommand(cmd, conn) })
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(s.Stop)
	return s
}

// ask sends cmd as a new client does and returns the open connection and
// the first reply line ("" when the server closed with no reply).
func ask(t *testing.T, cmd string) (net.Conn, string) {
	t.Helper()
	conn, err := net.Dial("unix", sockPath) //nolint:noctx // Unix socket, as in IPCSend
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.Write([]byte(cmd + "\n")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	_ = conn.SetReadDeadline(time.Time{})
	return conn, strings.TrimSuffix(line, "\n")
}

func (s *syncPad) ungrabs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p.ungrabs
}

// toggleBoth asks for a show both ways: IPC toggle and the toggle combo.
func toggleBoth(t *testing.T, l *threadedLoop) {
	t.Helper()
	if !IPCSend("toggle") {
		t.Fatal("IPCSend failed")
	}
	l.pad.send(Action{Type: ActionToggle})
	time.Sleep(100 * time.Millisecond)
}

func TestIPCReplies(t *testing.T) {
	app := &App{visible: true, wake: make(chan struct{}, 1), inputWake: make(chan struct{}, 1)}
	serveApp(t, app)
	for _, c := range []struct{ cmd, want string }{
		{"state", "shown"},
		{"nonsense", "error: unknown command"},
		{"toggle", ""}, // old clients: no reply
		{"ping", ""},
	} {
		if _, got := ask(t, c.cmd); got != c.want {
			t.Errorf("%s: reply %q, want %q", c.cmd, got, c.want)
		}
	}
	app.lock.Lock()
	app.visible = false
	app.lock.Unlock()
	if _, got := ask(t, "state"); got != "hidden" {
		t.Errorf("state when hidden: %q", got)
	}
}

// A hold hides the keyboard, releases the grab and blocks every show until
// the client closes; the keyboard then stays hidden.
func TestHoldBlocksShows(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	conn, got := ask(t, "hold")
	if got != "ok" {
		t.Fatalf("hold: reply %q", got)
	}
	if _, h, _ := l.win.counts(); h != 1 || l.pad.ungrabs() == 0 {
		t.Fatalf("at the reply: hides %d, ungrabs %d; want the hide done", h, l.pad.ungrabs())
	}
	toggleBoth(t, l)
	if s, _, _ := l.win.counts(); s != 0 {
		t.Errorf("shown %d times while held", s)
	}
	if _, st := ask(t, "state"); st != "held" {
		t.Errorf("state while held: %q", st)
	}
	_ = conn.Close()
	if !waitFor(func() bool { return l.app.state() == "hidden" }) {
		t.Fatalf("state %q after the client closed, want hidden", l.app.state())
	}
	if s, _, _ := l.win.counts(); s != 0 {
		t.Errorf("shown on release")
	}
	if !IPCSend("toggle") {
		t.Fatal("IPCSend failed")
	}
	if !waitFor(func() bool { s, _, _ := l.win.counts(); return s == 1 }) {
		t.Error("toggle did not show after the release")
	}
}

// The reply waits for main to hide the window: a client that grabs the pad
// on "ok" must not race the keyboard's own grab.
func TestHoldWaitsForHide(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	l.win.slowMs.Store(300)
	slowDraw(t, l)
	_, got := ask(t, "hold")
	if _, h, _ := l.win.counts(); got != "ok" || h != 1 {
		t.Errorf("reply %q with %d hides, want ok after the hide", got, h)
	}
}

// A hold outlasts the one-second limit on the first command.
func TestHoldOutlastsReadLimit(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	ask(t, "hold")
	time.Sleep(1300 * time.Millisecond)
	if st := l.app.state(); st != "held" {
		t.Errorf("state %q 1.3 s into a hold", st)
	}
}

// slowDraw starts a frame that main draws slowly (slowMs), and returns once
// main is in it.
func slowDraw(t *testing.T, l *threadedLoop) {
	t.Helper()
	select {
	case <-l.win.drawStarted: // the first frame's signal
	default:
	}
	l.pad.send(Action{Type: ActionNavigate, DX: 1})
	select {
	case <-l.win.drawStarted:
	case <-time.After(time.Second):
		t.Fatal("no draw")
	}
	if !waitFor(l.win.inDraw.Load) {
		t.Fatal("main is not in the slow draw")
	}
}

// Holds count: the keyboard stays held until the last one closes.
func TestHoldsCount(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	a, _ := ask(t, "hold")
	b, got := ask(t, "hold")
	if got != "ok" {
		t.Fatalf("second hold: %q", got)
	}
	_ = a.Close()
	time.Sleep(100 * time.Millisecond)
	if st := l.app.state(); st != "held" {
		t.Errorf("one of two holds closed: state %q", st)
	}
	toggleBoth(t, l)
	if s, _, _ := l.win.counts(); s != 0 {
		t.Errorf("shown with one hold left")
	}
	_ = b.Close()
	if !waitFor(func() bool { return l.app.state() == "hidden" }) {
		t.Errorf("both closed: state %q", l.app.state())
	}
}

// Stop (shutdown, restart) ends open holds.
func TestStopEndsHold(t *testing.T) {
	l := startThreaded(t, nil)
	s := serveApp(t, l.app)
	conn, _ := ask(t, "hold")
	s.Stop()
	if !waitFor(func() bool { return l.app.state() != "held" }) {
		t.Error("still held after Stop")
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Error("the held connection is still open after Stop")
	}
}

// flagConn records whether the restart flag was set when the reply was written.
type flagConn struct {
	bytes.Buffer
	app       *App
	flagAtOut bool
}

func (c *flagConn) Write(b []byte) (int, error) {
	c.flagAtOut = c.app.restart.Load()
	return c.Buffer.Write(b)
}

func (c *flagConn) WriteString(s string) (int, error) { return c.Write([]byte(s)) }

func TestRestartCommand(t *testing.T) {
	app := &App{visible: true, wake: make(chan struct{}, 1), inputWake: make(chan struct{}, 1)}
	app.running.Store(true)
	conn := &flagConn{app: app}
	app.ipcCommand("restart", conn)
	if got := conn.String(); got != "ok\n" || !conn.flagAtOut {
		t.Errorf("reply %q, restart set at the reply %v; want ok after the flag", got, conn.flagAtOut)
	}
	if app.running.Load() {
		t.Error("restart did not stop the app")
	}
}

// No binary found at start: restart says so and the keyboard keeps running.
func TestRestartRefused(t *testing.T) {
	app := &App{visible: true, restartErr: errors.New("not found")}
	app.running.Store(true)
	var conn bytes.Buffer
	app.ipcCommand("restart", &conn)
	if got := conn.String(); got != "error: cannot restart: not found\n" {
		t.Errorf("reply %q", got)
	}
	if app.restart.Load() || !app.running.Load() {
		t.Errorf("restart %v, running %v; want neither changed", app.restart.Load(), app.running.Load())
	}
}

// SIGTERM after a restart was asked for ends the app for good.
func TestQuitDropsRestart(t *testing.T) {
	app := &App{wake: make(chan struct{}, 1), inputWake: make(chan struct{}, 1)}
	app.running.Store(true)
	app.restart.Store(true)
	app.quit()
	if app.restart.Load() || app.running.Load() {
		t.Errorf("restart %v, running %v after quit", app.restart.Load(), app.running.Load())
	}
}

// A toggle and a hold in the same pass: the hold wins, shown or hidden, and
// is answered in that pass.
func TestToggleWithHold(t *testing.T) {
	for _, shown := range []bool{true, false} {
		l := newTestLoop(t)
		l.app.visible, l.app.shown = shown, shown
		l.app.togglePending = true
		done := l.app.hold()
		l.app.applyToggle()
		if l.app.visible || l.win.shows != 0 {
			t.Errorf("shown %v: visible %v, shows %d after toggle and hold", shown, l.app.visible, l.win.shows)
		}
		select {
		case <-done:
		default:
			t.Errorf("shown %v: the hold was not answered in the pass", shown)
		}
	}
}

// A grab still pending from a show (combo held) never lands once held.
func TestHoldCancelsPendingGrab(t *testing.T) {
	l := newTestLoop(t)
	l.app.config.Gamepad.Grab = true
	l.pad.held = true
	l.app.visible, l.app.shown = false, false
	l.app.togglePending = true
	l.app.applyToggle() // show: the grab waits for the buttons
	if !l.app.grabPending {
		t.Fatal("no pending grab after the show")
	}
	l.app.hold()
	l.app.applyToggle()
	l.advance(600)
	l.app.checkGrab()
	if l.pad.grabs != 0 {
		t.Errorf("grabbed %d times while held", l.pad.grabs)
	}
}

// A hold that timed out before the input side got to it does not hide.
func TestTimedOutHoldDoesNotHide(t *testing.T) {
	l := newTestLoop(t)
	done := make(chan struct{})
	l.app.holdWait = []chan struct{}{done} // holds back to 0: its client got a timeout
	l.app.applyToggle()
	if !l.app.visible || l.win.hides != 0 {
		t.Errorf("visible %v, hides %d: hidden for a hold that has gone", l.app.visible, l.win.hides)
	}
}

// Main too slow to hide: the hold answers error: timeout and does not stay counted.
func TestHoldTimeout(t *testing.T) {
	l := startThreaded(t, nil)
	serveApp(t, l.app)
	l.win.slowMs.Store(2600)
	slowDraw(t, l)
	if _, got := ask(t, "hold"); got != "error: timeout" {
		t.Errorf("reply %q, want error: timeout", got)
	}
	l.win.slowMs.Store(0)
	if !waitFor(func() bool { return l.app.state() != "held" }) {
		t.Error("still held after the timeout")
	}
}

func TestRestartArgs(t *testing.T) {
	args := []string{"gamepad-osk", "--daemon", "--theme", "nord"}
	env := []string{"HOME=/h", startHiddenEnv + "=0", "DISPLAY=:0"}
	gotArgs, gotEnv := restartArgs(args, env)
	if !slices.Equal(gotArgs, args) {
		t.Errorf("args %v, want %v", gotArgs, args)
	}
	want := []string{"HOME=/h", "DISPLAY=:0", startHiddenEnv + "=1"}
	if !slices.Equal(gotEnv, want) {
		t.Errorf("env %v, want %v", gotEnv, want)
	}
	if env[1] != startHiddenEnv+"=0" {
		t.Errorf("restartArgs changed its input: %v", env)
	}
}

func TestTakeStartHidden(t *testing.T) {
	for _, c := range []struct {
		val  string
		set  bool
		want bool
	}{{"1", true, true}, {"0", true, false}, {"", false, false}} {
		if c.set {
			t.Setenv(startHiddenEnv, c.val)
		} else {
			t.Setenv(startHiddenEnv, "")
			_ = os.Unsetenv(startHiddenEnv)
		}
		if got := takeStartHidden(); got != c.want {
			t.Errorf("%q: %v, want %v", c.val, got, c.want)
		}
		if _, ok := os.LookupEnv(startHiddenEnv); ok {
			t.Errorf("%q: still set after takeStartHidden", c.val)
		}
	}
}

// selfPath finds a bare name on PATH and makes every path absolute.
func TestSelfPath(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "osk-test-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // G306: must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if got, err := selfPath("osk-test-bin"); err != nil || got != bin {
		t.Errorf("bare name: %q, %v; want %q", got, err, bin)
	}
	t.Chdir(dir)
	if got, err := selfPath("./osk-test-bin"); err != nil || got != bin {
		t.Errorf("relative: %q, %v; want %q", got, err, bin)
	}
	if _, err := selfPath("no-such-osk"); err == nil {
		t.Error("missing binary: no error")
	}
}
