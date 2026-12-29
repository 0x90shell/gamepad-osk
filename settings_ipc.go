package main

// The settings window's side of the IPC: it keeps the keyboard hidden while
// open, shows it again on close if it was shown, and allows one window.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ipcAsk sends one command and returns the keyboard's one-line reply
func ipcAsk(cmd string) (string, error) {
	conn, err := dialKeyboard(time.Second)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	return askOn(conn, cmd, time.Second)
}

// dialKeyboard connects to the keyboard's socket; tests swap it
var dialKeyboard = func(timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	return d.DialContext(context.Background(), "unix", sockPath)
}

func askOn(conn net.Conn, cmd string, timeout time.Duration) (string, error) {
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := io.WriteString(conn, cmd+"\n"); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	_ = conn.SetDeadline(time.Time{})
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(line, "\n"), nil
}

// holdRetry is how soon a lost hold is taken again: after a Save restarts
// the keyboard, or systemd restarts it, before a toggle can show it
const holdRetry = 250 * time.Millisecond

// showRetry is how long a close keeps trying to show a keyboard it cannot reach
const showRetry = 3 * time.Second

// holdAskTimeout covers the keyboard's own wait for the hide (holdTimeout)
const holdAskTimeout = holdTimeout + time.Second

// keyboardHold keeps the running keyboard hidden while the settings window
// is open. A hold ends when the keyboard exits, so it is taken again until Close.
type keyboardHold struct {
	wasShown bool // the keyboard was shown when the window opened
	retry    time.Duration

	mu        sync.Mutex
	conn      net.Conn
	closed    bool
	held      bool
	gen       uint64        // count of holds taken; a restart is over when it grows
	restarted bool          // a restart was asked for: the keyboard may be between two holds
	onRaise   func()        // the keyboard's toggle came: bring the window to the front
	quiet     bool          // Close has begun: the window is gone, report nothing
	restartOn chan struct{} // closed when the restart running now ends; nil: none
	again     bool          // a Save came during the restart: one more after it
	closeOnce sync.Once

	ready     chan struct{} // the first try is over: held, or no keyboard
	readyOnce sync.Once
	done      chan struct{}
}

// startKeyboardHold asks for the keyboard's state, then holds it. It returns
// after the first try, so the window opens the pad after the keyboard let go.
func startKeyboardHold(retry time.Duration) *keyboardHold {
	h := &keyboardHold{retry: retry, ready: make(chan struct{}), done: make(chan struct{})}
	if st, err := ipcAsk("state"); err == nil {
		h.wasShown = st == "shown"
	}
	go h.run()
	<-h.ready
	return h
}

func (h *keyboardHold) run() {
	defer close(h.done)
	for {
		h.holdOnce()
		h.setReady() // the first try failed, or its hold ended
		h.mu.Lock()
		closed := h.closed
		h.mu.Unlock()
		if closed {
			return
		}
		time.Sleep(h.retry)
	}
}

// holdOnce takes a hold and keeps it until the keyboard ends it or Close
func (h *keyboardHold) holdOnce() {
	conn, err := dialKeyboard(time.Second)
	if err != nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = conn.Close()
		return
	}
	h.conn = conn
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.conn, h.held = nil, false
		h.mu.Unlock()
		_ = conn.Close()
	}()
	if reply, err := askOn(conn, "hold", holdAskTimeout); err != nil || reply != "ok" {
		return
	}
	h.mu.Lock()
	h.held = true
	h.gen++
	h.mu.Unlock()
	h.setReady()
	h.listen(conn)
}

// listen reads the hold until the keyboard ends it or Close closes it
func (h *keyboardHold) listen(conn net.Conn) {
	for lines := bufio.NewScanner(conn); lines.Scan(); {
		if lines.Text() == raiseLine {
			h.raise()
		}
	}
}

// raise runs onRaise with the lock: OnRaise(nil) returns once no call runs
func (h *keyboardHold) raise() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onRaise != nil {
		h.onRaise()
	}
}

// OnRaise sets what a raiseLine does; nil: nothing. f must not call the hold.
func (h *keyboardHold) OnRaise(f func()) {
	h.mu.Lock()
	h.onRaise = f
	h.mu.Unlock()
}

func (h *keyboardHold) setReady() { h.readyOnce.Do(func() { close(h.ready) }) }

// Held says whether the keyboard is held now
func (h *keyboardHold) Held() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.held
}

// restartWait is how long a restart may take before the window says the
// keyboard did not come back; tests shorten it
var restartWait = 5 * time.Second

// Restart asks the keyboard to restart and waits, in the background, for the
// new one to be held; report gets the note. A restart asked for while one
// runs is done once more after it.
func (h *keyboardHold) Restart(report func(string)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.restartOn != nil {
		h.again = true
		return
	}
	done := make(chan struct{})
	h.restartOn = done
	go func() {
		defer close(done)
		for {
			note := h.restartOnce()
			h.mu.Lock()
			if !h.again { // a queued restart runs even after Close began: the file changed after the first
				h.restartOn = nil
				quiet := h.quiet
				h.mu.Unlock()
				if !quiet {
					report(note)
				}
				return
			}
			h.again = false
			h.mu.Unlock()
		}
	}()
}

// Restarting says whether a restart is running
func (h *keyboardHold) Restarting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.restartOn != nil
}

// restartOnce asks for one restart. The keyboard is back when a new hold is
// taken: the old one may still count as held just after the keyboard said ok.
func (h *keyboardHold) restartOnce() string {
	h.mu.Lock()
	g := h.gen
	h.restarted = true
	h.mu.Unlock()
	if reply, err := ipcAsk("restart"); err != nil || reply != "ok" {
		Debugf("Settings: restart: %q %v", reply, err)
		return noRestartNote
	}
	for deadline := time.Now().Add(restartWait); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		h.mu.Lock()
		back := h.held && h.gen > g
		h.mu.Unlock()
		if back {
			return savedNote
		}
	}
	return notBackNote
}

// Close lets the keyboard go and shows it again if it was shown when the
// window opened. The show goes down the hold itself, so the keyboard drops
// the hold first; another client's hold still keeps it hidden. A restart
// still running is waited for first, so the show reaches the new keyboard.
func (h *keyboardHold) Close() {
	h.closeOnce.Do(h.close)
}

func (h *keyboardHold) close() {
	h.mu.Lock()
	on := h.restartOn
	h.quiet = true
	h.mu.Unlock()
	if on != nil {
		select {
		case <-on:
		case <-time.After(2 * (restartWait + 3*time.Second)): // two tries, each up to the dial, the ask and the wait
		}
	}
	h.mu.Lock()
	h.closed = true
	sent := false
	if h.conn != nil {
		if h.held && h.wasShown {
			_ = h.conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, err := io.WriteString(h.conn, "show\n")
			sent = err == nil
		}
		_ = h.conn.Close()
	}
	h.mu.Unlock()
	<-h.done
	if h.wasShown && !sent {
		// no hold to carry it (no keyboard, or between two holds). After a
		// restart the socket may be gone for a moment, so keep trying a little.
		retry := time.Duration(0)
		h.mu.Lock()
		if h.restarted {
			retry = showRetry
		}
		h.mu.Unlock()
		for deadline := time.Now().Add(retry); ; time.Sleep(100 * time.Millisecond) {
			if _, err := ipcAsk("show"); err == nil || time.Now().After(deadline) {
				break
			}
		}
	}
}

var errSettingsOpen = errors.New("the settings window is already open")

// settingsLockPath sits next to the socket, so it is per user
func settingsLockPath() string {
	return strings.TrimSuffix(sockPath, ".sock") + "-settings.lock"
}

// settingsLock allows one settings window. The kernel frees the lock when the
// process ends, a crash included.
func settingsLock() (*os.File, error) {
	path := settingsLockPath()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G304: our own runtime file
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("cannot open %s (another user made it?): %w", path, err)
		}
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // G115: a file descriptor fits
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errSettingsOpen
		}
		return nil, err
	}
	return f, nil
}
