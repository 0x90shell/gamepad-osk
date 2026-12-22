package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// KWin points X11 at a placeholder window while a Wayland window has the focus. This reads it with a small X11
// client, not Xlib, which can hang or end the process when XWayland does.

const x11Timeout = 250 * time.Millisecond

var (
	errX11       = errors.New("unexpected X11 answer")
	procComms    = readProcComms
	dialXWayland = func() (net.Conn, error) { return dialX11(os.Getenv("DISPLAY")) }
)

// readWaylandFocused is true only if a Wayland window surely has the focus.
func readWaylandFocused() bool {
	kwin, xwayland := false, false
	for _, comm := range procComms() { // Contains: NixOS wraps them, as in .Xwayland-wrapp
		kwin = kwin || strings.Contains(comm, "kwin_wayland")
		xwayland = xwayland || strings.Contains(comm, "Xwayland")
	}
	if !kwin {
		return false
	}
	if !xwayland { // no X11 window can be there, and connecting would start XWayland
		return true
	}
	conn, err := dialXWayland()
	if err != nil {
		Debugf("Accents: no XWayland connection: %v", err)
		return false
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(x11Timeout))
	name, data := x11Cookie(os.Getenv("XAUTHORITY"), x11Number(os.Getenv("DISPLAY")))
	wayland, err := placeholderFocused(conn, name, data)
	if err != nil {
		Debugf("Accents: XWayland focus unknown: %v", err)
	}
	return wayland && err == nil
}

// readProcComms lists the names of this user's processes.
func readProcComms() []string {
	var comms []string
	names, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, name := range names {
		var st syscall.Stat_t
		if syscall.Stat(name, &st) != nil || int(st.Uid) != os.Getuid() {
			continue
		}
		if b, err := os.ReadFile(name); err == nil { //nolint:gosec // G304: /proc path
			comms = append(comms, strings.TrimSpace(string(b)))
		}
	}
	return comms
}

// x11Number is the display number of a local DISPLAY (":0" or ":0.0"), empty for any other.
func x11Number(display string) string {
	number, ok := strings.CutPrefix(display, ":")
	if !ok {
		return ""
	}
	number, _, _ = strings.Cut(number, ".")
	return number
}

func dialX11(display string) (net.Conn, error) {
	number := x11Number(display)
	if number == "" {
		return nil, errors.New("DISPLAY is not a local display")
	}
	path := "/tmp/.X11-unix/X" + number
	dialer := net.Dialer{Timeout: x11Timeout}
	conn, err := dialer.DialContext(context.Background(), "unix", path) //nolint:gosec // G704: a local socket
	if err != nil {
		return dialer.DialContext(context.Background(), "unix", "@"+path) //nolint:gosec // G704: a local socket
	}
	return conn, nil
}

// x11Cookie finds the display's cookie in an Xauthority file, or returns nothing.
func x11Cookie(path, number string) (name, data string) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the session's own XAUTHORITY
	if err != nil {
		return "", ""
	}
	field := func() string {
		if len(b) < 2 {
			b = nil
			return ""
		}
		n := int(binary.BigEndian.Uint16(b))
		if len(b) < 2+n {
			b = nil
			return ""
		}
		s := string(b[2 : 2+n])
		b = b[2+n:]
		return s
	}
	for len(b) > 2 {
		b = b[2:] // address family
		_, num, name, data := field(), field(), field(), field()
		if name == "MIT-MAGIC-COOKIE-1" && (num == "" || num == number) {
			return name, data
		}
	}
	return "", ""
}

// placeholderFocused reports whether both the active window and the input focus are KWin's placeholder: an
// input-only 1x1 window at -1,-1. After a crash, on a locked screen or during a switch only one of them is.
func placeholderFocused(conn io.ReadWriter, authName, authData string) (bool, error) {
	root, err := x11Setup(conn, authName, authData)
	if err != nil {
		return false, err
	}
	le := binary.LittleEndian
	const atomName = "_NET_ACTIVE_WINDOW"
	req := []byte{16, 1, 0, 0} // InternAtom, only if it exists
	req = le.AppendUint16(req, uint16(len(atomName)))
	req = append(req, 0, 0)
	atom, err := x11Call(conn, append(req, x11Pad(atomName)...))
	if err != nil {
		return false, err
	}
	req = []byte{20, 0, 0, 0} // GetProperty, one window
	for _, v := range []uint32{root, le.Uint32(atom[8:]), 33, 0, 1} {
		req = le.AppendUint32(req, v)
	}
	prop, err := x11Call(conn, req)
	if err != nil {
		return false, err
	}
	focus, err := x11Call(conn, []byte{43, 0, 0, 0}) // GetInputFocus
	if err != nil {
		return false, err
	}
	if prop[1] != 32 || le.Uint32(prop[16:]) != 1 || len(prop) < 36 {
		return false, nil
	}
	win := le.Uint32(prop[32:])
	if win == 0 || win != le.Uint32(focus[8:]) {
		return false, nil
	}
	attrs, err := x11Call(conn, le.AppendUint32([]byte{3, 0, 0, 0}, win)) // GetWindowAttributes
	if err != nil || len(attrs) < 44 {
		return false, err
	}
	geom, err := x11Call(conn, le.AppendUint32([]byte{14, 0, 0, 0}, win)) // GetGeometry
	if err != nil {
		return false, err
	}
	const inputOnly = 2
	const minusOne = 0xffff
	return le.Uint16(attrs[12:]) == inputOnly && attrs[27] == 1 && // override-redirect
		le.Uint16(geom[12:]) == minusOne && le.Uint16(geom[14:]) == minusOne &&
		le.Uint16(geom[16:]) == 1 && le.Uint16(geom[18:]) == 1, nil
}

// x11Setup opens the session and returns the root window.
func x11Setup(conn io.ReadWriter, authName, authData string) (uint32, error) {
	le := binary.LittleEndian
	req := []byte{'l', 0, 11, 0, 0, 0}
	req = le.AppendUint16(req, uint16(len(authName))) //nolint:gosec // G115: from a 16-bit length
	req = le.AppendUint16(req, uint16(len(authData))) //nolint:gosec // G115: from a 16-bit length
	req = append(req, 0, 0)
	req = append(req, x11Pad(authName)...)
	req = append(req, x11Pad(authData)...)
	if _, err := conn.Write(req); err != nil {
		return 0, err
	}
	head := make([]byte, 8)
	if _, err := io.ReadFull(conn, head); err != nil {
		return 0, err
	}
	body := make([]byte, 4*int(le.Uint16(head[6:])))
	if _, err := io.ReadFull(conn, body); err != nil {
		return 0, err
	}
	if head[0] != 1 || len(body) < 32 {
		return 0, errors.New("XWayland refused the connection")
	}
	// the vendor name, then 8 bytes per pixmap format, then the first screen, which starts with its root
	screen := 32 + (int(le.Uint16(body[16:]))+3)&^3 + 8*int(body[21])
	if len(body) < screen+4 {
		return 0, errX11
	}
	return le.Uint32(body[screen:]), nil
}

// x11Call sends one request, fills in its length and returns the reply (at least 32 bytes).
func x11Call(conn io.ReadWriter, req []byte) ([]byte, error) {
	binary.LittleEndian.PutUint16(req[2:], uint16(len(req)/4)) //nolint:gosec // G115: short requests
	if _, err := conn.Write(req); err != nil {
		return nil, err
	}
	for {
		reply := make([]byte, 32)
		if _, err := io.ReadFull(conn, reply); err != nil {
			return nil, err
		}
		switch reply[0] {
		case 0:
			return nil, errX11
		case 1:
			extra := binary.LittleEndian.Uint32(reply[4:])
			if extra > 64 { // more than any answer asked for here
				return nil, errX11
			}
			full := make([]byte, 32+4*extra)
			copy(full, reply)
			_, err := io.ReadFull(conn, full[32:])
			return full, err
		} // else an event sent to every client
	}
}

// x11Pad fills s up to a multiple of 4 bytes.
func x11Pad(s string) []byte {
	return append([]byte(s), make([]byte, (4-len(s)%4)%4)...)
}
