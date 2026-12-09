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
func ipcAsk(cmd string, timeout time.Duration) (string, error) {
	conn, err := dialKeyboard(timeout)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	return askOn(conn, cmd, timeout)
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
	closeOnce sync.Once

	ready     chan struct{} // the first try is over: held, or no keyboard
	readyOnce sync.Once
	done      chan struct{}
}

// startKeyboardHold asks for the keyboard's state, then holds it. It returns
// after the first try, so the window opens the pad after the keyboard let go.
func startKeyboardHold(retry time.Duration) *keyboardHold {
	h := &keyboardHold{retry: retry, ready: make(chan struct{}), done: make(chan struct{})}
	if st, err := ipcAsk("state", time.Second); err == nil {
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
	h.mu.Unlock()
	h.setReady()
	_, _ = io.Copy(io.Discard, conn) // until the keyboard ends it or Close closes it
}

func (h *keyboardHold) setReady() { h.readyOnce.Do(func() { close(h.ready) }) }

// Held says whether the keyboard is held now
func (h *keyboardHold) Held() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.held
}

// Close lets the keyboard go and shows it again if it was shown when the
// window opened. The show goes down the hold itself, so the keyboard drops
// the hold first; another client's hold still keeps it hidden.
func (h *keyboardHold) Close() {
	h.closeOnce.Do(h.close)
}

func (h *keyboardHold) close() {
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
		// no hold to carry it (no keyboard, or between two holds)
		_, _ = ipcAsk("show", time.Second)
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
