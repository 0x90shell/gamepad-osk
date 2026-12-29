package main

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type fakeText struct {
	sent   string
	fails  bool
	closed int
}

func (f *fakeText) send(text string) bool {
	if f.fails {
		return false
	}
	f.sent += text
	return true
}

func (f *fakeText) close() { f.closed++ }

// Text goes through KWin only when it is ready and a Wayland window surely has the focus.
func TestTypeKWin(t *testing.T) {
	oldOpen, oldFocus := openKWinText, waylandFocused
	defer func() { openKWinText, waylandFocused = oldOpen, oldFocus }()
	for _, tc := range []struct {
		name                   string
		noKWin, xwayland, fail bool
		want                   bool
		sent                   string
	}{
		{name: "wayland window", want: true, sent: "é"},
		{name: "xwayland window or unsure", xwayland: true},
		{name: "no text from KWin", noKWin: true},
		{name: "lost before sending", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeText{fails: tc.fail}
			asked := false
			openKWinText = func() textConn {
				if tc.noKWin {
					return nil
				}
				return f
			}
			waylandFocused = func() bool { asked = true; return !tc.xwayland }
			if got := typeKWin(0xe9); got != tc.want {
				t.Errorf("typed %v, want %v", got, tc.want)
			}
			if f.sent != tc.sent {
				t.Errorf("sent %q, want %q", f.sent, tc.sent)
			}
			if tc.noKWin {
				if asked {
					t.Error("looked for XWayland on a desktop without KWin's text")
				}
			} else if f.closed != 1 {
				t.Errorf("closed %d times, want 1", f.closed)
			}
		})
	}
}

type fakeXWin struct {
	class      uint16
	override   byte
	x, y, w, h int16
}

const (
	fakeRoot = 0x3a1
	fakeAtom = 0x155
	holder   = 0x600001 // KWin's placeholder
	xapp     = 0x800005
	noProp   = 0xffffffff
)

// fakeX11 answers as XWayland does with the active window and input focus given.
type fakeX11 struct {
	active, focus uint32
	holder        fakeXWin
	refuse, event bool
	hangAt        byte   // never answer this request
	errorAt       byte   // answer it with an X error
	auth          string // the cookie it got
}

func (f *fakeX11) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	le := binary.LittleEndian
	head := make([]byte, 12)
	if _, err := io.ReadFull(c, head); err != nil {
		return
	}
	name := make([]byte, (int(le.Uint16(head[6:]))+3)&^3)
	data := make([]byte, (int(le.Uint16(head[8:]))+3)&^3)
	_, _ = io.ReadFull(c, name)
	_, _ = io.ReadFull(c, data)
	f.auth = string(data)
	const vendor = "Fake X" // 6 bytes: needs padding
	setup := make([]byte, 8+32+8+2*8+40)
	body := setup[8:]
	le.PutUint16(body[16:], uint16(len(vendor)))
	body[20], body[21] = 1, 2 // one screen, two pixmap formats
	le.PutUint32(body[32+8+2*8:], fakeRoot)
	setup[0] = 1
	if f.refuse {
		setup[0] = 0
	}
	le.PutUint16(setup[6:], uint16(len(body)/4)) //nolint:gosec // G115: 24
	_, _ = c.Write(setup)
	for {
		h := make([]byte, 4)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		args := make([]byte, 4*int(le.Uint16(h[2:]))-4)
		if _, err := io.ReadFull(c, args); err != nil {
			return
		}
		if h[0] == f.hangAt {
			time.Sleep(3 * time.Second)
			return
		}
		r := make([]byte, 32)
		r[0] = 1
		win := fakeXWin{1, 0, 0, 0, 800, 600}
		if len(args) >= 4 && le.Uint32(args) == holder {
			win = f.holder
		}
		switch h[0] {
		case 16:
			le.PutUint32(r[8:], fakeAtom)
		case 20:
			if le.Uint32(args) != fakeRoot || le.Uint32(args[4:]) != fakeAtom {
				r[0] = 0
			} else if f.active != noProp {
				r[1] = 32
				le.PutUint32(r[4:], 1)
				le.PutUint32(r[16:], 1)
				r = slices.Concat(r, le.AppendUint32(nil, f.active))
			}
		case 43:
			le.PutUint32(r[8:], f.focus)
		case 3:
			r = slices.Concat(r, make([]byte, 12))
			le.PutUint32(r[4:], 3)
			le.PutUint16(r[12:], win.class)
			r[27] = win.override
		case 14:
			for i, v := range []int16{win.x, win.y, win.w, win.h} {
				le.PutUint16(r[12+2*i:], uint16(v)) //nolint:gosec // G115: same bits
			}
		}
		if h[0] == f.errorAt { // the rest looks like an answer
			r[0] = 0
		}
		if f.event {
			_, _ = c.Write(append([]byte{34}, make([]byte, 31)...)) // MappingNotify goes to every client
		}
		_, _ = c.Write(r)
	}
}

// Only KWin's placeholder in both places means a Wayland window. The rows are states read on Plasma 6.8.
func TestReadWaylandFocused(t *testing.T) {
	oldComms, oldDial := procComms, dialXWayland
	defer func() { procComms, dialXWayland = oldComms, oldDial }()
	placeholder := fakeXWin{2, 1, -1, -1, 1, 1}
	both := []string{"systemd", "kwin_wayland", "Xwayland"}
	for _, tc := range []struct {
		name  string
		comms []string
		x     fakeX11
		dead  bool // no connection
		dials int
		want  bool
	}{
		{"wayland window", both, fakeX11{active: holder, focus: holder, holder: placeholder}, false, 1, true},
		{"with an event between", both, fakeX11{active: holder, focus: holder, holder: placeholder, event: true}, false, 1, true},
		{"xwayland window", both, fakeX11{active: xapp, focus: xapp, holder: placeholder}, false, 1, false},
		{"locked screen", both, fakeX11{active: xapp, focus: holder, holder: placeholder}, false, 1, false},
		{"x11 window takes the input focus", both, fakeX11{active: holder, focus: xapp, holder: placeholder}, false, 1, false},
		{"nothing active", both, fakeX11{active: 0, focus: 0, holder: placeholder}, false, 1, false},
		{"xwayland just restarted", both, fakeX11{active: 0, focus: holder, holder: placeholder}, false, 1, false},
		{"no active window property", both, fakeX11{active: noProp, focus: holder, holder: placeholder}, false, 1, false},
		{"visible window", both, fakeX11{active: holder, focus: holder, holder: fakeXWin{1, 1, -1, -1, 1, 1}}, false, 1, false},
		{"managed window", both, fakeX11{active: holder, focus: holder, holder: fakeXWin{2, 0, -1, -1, 1, 1}}, false, 1, false},
		{"other x", both, fakeX11{active: holder, focus: holder, holder: fakeXWin{2, 1, 0, -1, 1, 1}}, false, 1, false},
		{"other y", both, fakeX11{active: holder, focus: holder, holder: fakeXWin{2, 1, -1, 0, 1, 1}}, false, 1, false},
		{"wide", both, fakeX11{active: holder, focus: holder, holder: fakeXWin{2, 1, -1, -1, 9, 1}}, false, 1, false},
		{"tall", both, fakeX11{active: holder, focus: holder, holder: fakeXWin{2, 1, -1, -1, 1, 9}}, false, 1, false},
		{"refused", both, fakeX11{active: holder, focus: holder, holder: placeholder, refuse: true}, false, 1, false},
		{"window gone", both, fakeX11{active: holder, focus: holder, holder: placeholder, errorAt: 14}, false, 1, false},
		{"hangs", both, fakeX11{active: holder, focus: holder, holder: placeholder, hangAt: 43}, false, 1, false},
		{"no connection", both, fakeX11{}, true, 1, false},
		{"no xwayland", []string{"kwin_wayland"}, fakeX11{}, true, 0, true},
		{"wrapped names", []string{".kwin_wayland-w", ".Xwayland-wrapp"}, fakeX11{active: xapp, focus: xapp}, false, 1, false},
		{"no kwin seen", []string{"systemd"}, fakeX11{}, true, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DISPLAY", ":0")
			t.Setenv("XAUTHORITY", "")
			dials := 0
			procComms = func() []string { return tc.comms }
			dialXWayland = func() (net.Conn, error) {
				dials++
				if tc.dead {
					return nil, errors.New("no socket")
				}
				here, there := net.Pipe()
				go tc.x.serve(there)
				return here, nil
			}
			start := time.Now()
			if got := readWaylandFocused(); got != tc.want {
				t.Errorf("wayland %v, want %v", got, tc.want)
			}
			if took := time.Since(start); took > 1500*time.Millisecond {
				t.Errorf("took %v", took)
			}
			if dials != tc.dials {
				t.Errorf("%d connections, want %d", dials, tc.dials)
			}
		})
	}
}

func TestX11Cookie(t *testing.T) {
	entry := func(fields ...string) []byte {
		b := []byte{1, 0} // address family
		for _, f := range fields {
			b = binary.BigEndian.AppendUint16(b, uint16(len(f))) //nolint:gosec // G115: short
			b = append(b, f...)
		}
		return b
	}
	const cookie = "MIT-MAGIC-COOKIE-1"
	other := entry("host", "7", cookie, "seven")
	for _, tc := range []struct {
		name string
		file []byte
		want string
	}{
		{"second entry", append(other, entry("host", "0", cookie, "zero")...), "zero"},
		{"any display", entry("host", "", cookie, "any"), "any"},
		{"other display only", other, ""},
		{"other kind", entry("host", "0", "XDM-AUTHORIZATION-1", "x"), ""},
		{"cut short", entry("host", "0", cookie, "zero")[:20], ""},
		{"empty", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "xauth")
			if err := os.WriteFile(path, tc.file, 0o600); err != nil {
				t.Fatal(err)
			}
			name, data := x11Cookie(path, "0")
			if data != tc.want || (name == cookie) != (tc.want != "") {
				t.Errorf("got %q %q, want %q", name, data, tc.want)
			}
		})
	}
}

func TestX11Number(t *testing.T) {
	for display, want := range map[string]string{":0": "0", ":1.0": "1", "": "", "host:0": "", "localhost:10.0": ""} {
		if got := x11Number(display); got != want {
			t.Errorf("%q: %q, want %q", display, got, want)
		}
	}
}
