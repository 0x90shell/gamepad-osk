package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

func initSockPath() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "gamepad-osk.sock")
	}
	// Under sudo, XDG_RUNTIME_DIR is unset but the real user's dir exists
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		if u, err := user.Lookup(sudoUser); err == nil {
			dir := "/run/user/" + u.Uid
			if info, err := os.Stat(dir); err == nil && info.IsDir() { //nolint:gosec // G703: trusted /run/user path from user.Lookup
				return filepath.Join(dir, "gamepad-osk.sock")
			}
		}
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("gamepad-osk-%d.sock", os.Getuid()))
}

var sockPath = initSockPath()

// errInstanceRunning means a live instance already listens on the socket.
var errInstanceRunning = errors.New("another instance is listening")

// IPCServer takes one command per connection. onCommand may answer and keep it (hold) until the client closes.
type IPCServer struct {
	listener  net.Listener
	onCommand func(cmd string, conn net.Conn)
	running   atomic.Bool

	mu    sync.Mutex
	conns map[net.Conn]struct{} // open connections, closed by Stop
}

func NewIPCServer(onCommand func(cmd string, conn net.Conn)) *IPCServer {
	return &IPCServer{onCommand: onCommand, conns: map[net.Conn]struct{}{}}
}

func (s *IPCServer) Start() error {
	Debugf("IPC socket: %s (XDG_RUNTIME_DIR=%s)", sockPath, os.Getenv("XDG_RUNTIME_DIR"))
	l, err := net.Listen("unix", sockPath) //nolint:noctx // Unix socket, no context needed
	if err != nil {
		if isAddrInUse(err) {
			if IPCSend("ping") {
				// Live instance owns this socket
				return fmt.Errorf("%w on %s", errInstanceRunning, sockPath)
			}
			// Can't connect: could be stale (crash) or permission mismatch (sudo).
			// Only remove if we own the file or are root.
			if canRemoveSocket(sockPath) {
				Debugf("Removed stale socket %s", sockPath)
				_ = os.Remove(sockPath)
				l, err = net.Listen("unix", sockPath) //nolint:noctx // Unix socket, no context needed
			} else {
				return fmt.Errorf("socket %s exists but is not connectable (owned by another user?)", sockPath)
			}
		}
		if err != nil {
			return err
		}
	}
	s.listener = l
	s.running.Store(true)
	log.Printf("IPC: listening on %s", sockPath)
	go s.listen()
	return nil
}

func (s *IPCServer) listen() {
	for s.running.Load() {
		conn, err := s.listener.Accept()
		if err != nil {
			if !s.running.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond) // e.g. out of fds: do not spin
			continue
		}
		// Each connection gets its own goroutine. A held one must not block --toggle.
		go s.serve(conn)
	}
}

// serve reads one command. A client that sends nothing is dropped after a second.
func (s *IPCServer) serve(conn net.Conn) {
	if !s.track(conn) {
		_ = conn.Close()
		return
	}
	defer s.untrack(conn)
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 256)
	n, _ := conn.Read(buf)
	if n == 0 {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	s.onCommand(parseCommand(buf[:n]), conn)
}

// parseCommand reads a command. Old clients send "toggle" with no newline. New ones end it with one.
func parseCommand(b []byte) string {
	return strings.TrimRight(string(b), "\r\n")
}

func (s *IPCServer) track(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running.Load() {
		return false
	}
	s.conns[conn] = struct{}{}
	return true
}

func (s *IPCServer) untrack(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
	_ = conn.Close()
}

// Stop closes the listener and removes the socket only if this server made it.
// A server that failed to start must not remove the owner's socket.
func (s *IPCServer) Stop() {
	s.mu.Lock()
	s.running.Store(false)
	for conn := range s.conns {
		_ = conn.Close() // ends a hold
	}
	s.mu.Unlock()
	if s.listener == nil {
		return
	}
	_ = s.listener.Close()
	_ = os.Remove(sockPath)
}

func IPCSend(cmd string) bool {
	conn, err := net.Dial("unix", sockPath) //nolint:noctx // Unix socket IPC, no context needed
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte(cmd))
	return true
}

// socketOwnedByOther returns true if the socket file exists and is owned by
// a different user. Root is excluded (root can always connect).
func socketOwnedByOther(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	uid := os.Getuid()
	if uid == 0 {
		return false // root can connect to anything
	}
	return uint32(uid) != stat.Uid //nolint:gosec // G115: uid fits in uint32
}

// canRemoveSocket returns true if the current process can safely remove the socket.
// Only remove if we own the file or are root; don't nuke another user's live socket
// just because we can't connect (permission mismatch from sudo).
func canRemoveSocket(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	uid := os.Getuid()
	return uid == 0 || uint32(uid) == stat.Uid //nolint:gosec // G115: uid fits in uint32
}

func isAddrInUse(err error) bool {
	if opErr, ok := errors.AsType[*net.OpError](err); ok {
		if sysErr, ok := errors.AsType[*os.SyscallError](opErr.Err); ok {
			return errors.Is(sysErr.Err, syscall.EADDRINUSE)
		}
	}
	return false
}

// holdTimeout is the longest wait for the hide before a hold answers.
const holdTimeout = 2 * time.Second

// ipcCommand runs one IPC command. toggle and ping get no reply. Old clients send them and close.
func (app *App) ipcCommand(cmd string, conn io.ReadWriter) {
	switch cmd {
	case "toggle":
		app.requestToggle()
	case "ping":
		// Instance check: connection success is the answer
	case "state":
		reply(conn, app.state())
	case "hold":
		app.serveHold(conn)
	case "show":
		app.requestShow()
		reply(conn, "ok")
	case "info":
		reply(conn, app.info())
	case "restart":
		if app.restartErr != nil {
			reply(conn, "error: cannot restart: "+app.restartErr.Error())
			return
		}
		app.restart.Store(true) // before the reply: the client may act on it
		reply(conn, "ok")
		log.Printf("IPC: restarting")
		app.stop()
	default:
		reply(conn, "error: unknown command")
	}
}

// info tells the settings window what the keyboard uses: load (the file
// read, "" for the defaults), save (where saves go), device ("" with no pad),
// and for the preview monw (monitor width) and daemon. Values are quoted.
func (app *App) info() string {
	app.lock.Lock()
	dev := app.padPath
	app.lock.Unlock()
	return "load=" + strconv.Quote(configSource.Path) + "\tsave=" + strconv.Quote(savePath()) +
		"\tdevice=" + strconv.Quote(dev) + "\tmonw=" + strconv.Quote(strconv.Itoa(int(app.mon.W))) +
		"\tdaemon=" + strconv.Quote(strconv.FormatBool(app.daemon))
}

// parseInfo reads an info reply into its fields
func parseInfo(line string) (map[string]string, error) {
	out := map[string]string{}
	for f := range strings.SplitSeq(line, "\t") {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			return nil, fmt.Errorf("bad info field %q", f)
		}
		s, err := strconv.Unquote(v)
		if err != nil {
			return nil, fmt.Errorf("bad info value %q: %w", v, err)
		}
		out[k] = s
	}
	return out, nil
}

// requestShow shows the keyboard at the next pass, unless a hold keeps it
// hidden. The settings window sends it on close if the keyboard was shown.
func (app *App) requestShow() {
	app.lock.Lock()
	app.showPending = true
	app.lock.Unlock()
	app.wakeInput()
}

// reply sends one line back. The client may be gone already.
func reply(w io.Writer, line string) {
	_, _ = io.WriteString(w, line+"\n")
}

// state is "held" while a hold is open, else "shown" or "hidden".
func (app *App) state() string {
	app.lock.Lock()
	defer app.lock.Unlock()
	switch {
	case app.holds > 0:
		return "held"
	case app.visible:
		return "shown"
	}
	return "hidden"
}

// serveHold keeps the keyboard hidden and the pad ungrabbed until the client closes
// (or half-closes) or dies. It answers once the hide is done, so the client can grab the pad.
// A "show" line before the close shows the keyboard once the hold is gone, in that order.
func (app *App) serveHold(conn io.ReadWriter) {
	done := app.hold()
	show := false
	defer func() {
		app.unhold()
		if show {
			app.requestShow()
		}
	}()
	select {
	case <-done:
		reply(conn, "ok")
	case <-time.After(holdTimeout):
		reply(conn, "error: timeout")
		return
	}
	front, gone := app.addHolder(), make(chan struct{})
	defer app.dropHolder(front)
	defer close(gone)
	go func() {
		for {
			select {
			case <-front:
				reply(conn, raiseLine)
			case <-gone:
				return
			}
		}
	}()
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if parseCommand([]byte(line)) == "show" {
			show = true
		}
		if err != nil {
			return
		}
	}
}

// raiseLine asks the client of a hold to bring its window to the front: a
// toggle came while the hold keeps the keyboard hidden
const raiseLine = "raise"

func (app *App) addHolder() chan struct{} {
	front := make(chan struct{}, 1)
	app.lock.Lock()
	defer app.lock.Unlock()
	if app.holders == nil {
		app.holders = map[chan struct{}]struct{}{}
	}
	app.holders[front] = struct{}{}
	return front
}

func (app *App) dropHolder(front chan struct{}) {
	app.lock.Lock()
	delete(app.holders, front)
	app.lock.Unlock()
}

// raiseHolders sends every hold a raiseLine. Call with the lock.
func (app *App) raiseHolders() {
	for front := range app.holders {
		notify(front)
	}
}

func (app *App) hold() <-chan struct{} {
	done := make(chan struct{})
	app.lock.Lock()
	app.holds++
	app.holdWait = append(app.holdWait, done)
	n := app.holds
	app.lock.Unlock()
	log.Printf("IPC: held (%d), the keyboard stays hidden", n)
	app.wakeInput()
	return done
}

func (app *App) unhold() {
	app.lock.Lock()
	app.holds--
	n := app.holds
	if n == 0 {
		app.syncPending = true
	}
	app.lock.Unlock()
	app.wakeInput()
	log.Printf("IPC: hold released (%d left)", n)
}
