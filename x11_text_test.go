package main

import (
	"encoding/binary"
	"io"
	"os"
	"slices"
	"testing"
	"time"
)

type fakeX11Keys struct {
	key   int
	log   *[]string
	start time.Time
	after time.Duration // from borrow to giveBack
}

func (f *fakeX11Keys) borrow(cp int) int {
	*f.log = append(*f.log, "borrow "+string(rune(cp))) //nolint:gosec // G115: a character
	f.start = time.Now()
	return f.key
}

func (f *fakeX11Keys) giveBack() {
	*f.log = append(*f.log, "give back")
	f.after = time.Since(f.start)
}

func TestTypeX11(t *testing.T) {
	oldOpen, oldComms := openX11Keymap, procComms
	defer func() { openX11Keymap, procComms = oldOpen, oldComms }()
	typed := []string{"borrow é", "give back"}
	for _, tc := range []struct {
		name, display, wayland, xmodifiers string
		comms                              []string
		noServer                           bool
		key                                int
		want                               bool
		log                                []string
	}{
		{name: "typed", display: ":0", key: 240, want: true, log: typed},
		{name: "no input method", display: ":0", xmodifiers: "@im=none", comms: []string{"Xorg", "xfwm4"}, key: 240, want: true, log: typed},
		{name: "no free key", display: ":0", log: typed},
		{name: "no server that reads us", display: ":0", noServer: true, key: 240},
		{name: "wayland", display: ":0", wayland: "wayland-0", key: 240},
		{name: "no display", key: 240},
		{name: "ibus", display: ":0", comms: []string{"Xorg", "ibus-daemon"}, key: 240},
		{name: "fcitx5", display: ":0", comms: []string{"fcitx5"}, key: 240},
		{name: "another input method", display: ":0", xmodifiers: "@im=uim", key: 240},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DISPLAY", tc.display)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			t.Setenv("XMODIFIERS", tc.xmodifiers)
			var log []string
			keys := &fakeX11Keys{key: tc.key, log: &log}
			openX11Keymap = func() x11Keymap {
				if tc.noServer {
					return nil
				}
				return keys
			}
			procComms = func() []string { return tc.comms }
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			got := (&Injector{fd: w}).typeX11(0xe9)
			_ = w.Close()
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || !slices.Equal(log, tc.log) {
				t.Errorf("typed %v, %q; want %v, %q", got, log, tc.want, tc.log)
			}
			if !tc.want {
				if len(b) != 0 {
					t.Errorf("sent %d bytes and said it typed nothing", len(b))
				}
				return
			}
			var values []byte
			for ; len(b) >= 24; b = b[24:] {
				if binary.LittleEndian.Uint16(b[16:]) == evKey {
					if code := binary.LittleEndian.Uint16(b[18:]); code != 240 {
						t.Errorf("sent key %d, want 240", code)
					}
					values = append(values, b[20])
				}
			}
			if !slices.Equal(values, []byte{1, 0}) {
				t.Errorf("key events %v, want a press and a release", values)
			}
			if keys.after < 80*time.Millisecond {
				t.Errorf("the key was given back after %v: a busy app needs 30 ms held and 50 ms after", keys.after)
			}
		})
	}
}

func TestX11Keymap(t *testing.T) {
	x11Child(t, "TestX11Keymap", func(t *testing.T) {
		before := testErrorHandler()
		if connectX11(uinputName) != nil {
			t.Fatal("connected to a server that does not read our keyboard")
		}
		if connectX11("Xvfb mouse") != nil {
			t.Fatal("took a mouse for a keyboard")
		}
		testSetCaps(1)
		for _, tc := range []struct {
			cp  int
			sym uint
		}{{0xe9, 0xe9}, {0xc9, 0xc9}, {0x151, 0x1000151}, {0x20ac, 0x10020ac}} {
			keys := connectX11("Xvfb keyboard")
			if keys == nil {
				t.Fatal("no connection")
			}
			key := keys.borrow(tc.cp)
			if key < 1 || key > 247 {
				t.Fatalf("key %d is outside what a uinput key can reach", key)
			}
			if plain, shifted := testKeysyms(key + 8); plain != tc.sym || shifted != tc.sym {
				t.Errorf("%#x: the key gives %#x and %#x with Shift, want %#x", tc.cp, plain, shifted, tc.sym)
			}
			if testCaps() {
				t.Errorf("%#x: Caps Lock is still on", tc.cp)
			}
			keys.giveBack()
			if plain, _ := testKeysyms(key + 8); plain != 0 {
				t.Errorf("%#x: the key still gives %#x afterwards", tc.cp, plain)
			}
			if !testCaps() {
				t.Errorf("%#x: Caps Lock was lost", tc.cp)
			}
		}
		testSetCaps(0)
		keys := connectX11("Xvfb keyboard")
		testXError(keys)
		if key := keys.borrow(0xe9); key != 0 {
			t.Errorf("borrowed key %d after an X error", key)
		}
		keys.giveBack()
		if testErrorHandler() != before {
			t.Error("the X error handler was not put back")
		}
		testFillKeycodes()
		keys = connectX11("Xvfb keyboard")
		if key := keys.borrow(0xe9); key != 0 {
			t.Errorf("borrowed key %d, but none was free", key)
		}
		keys.giveBack()
		if testCaps() {
			t.Error("Caps Lock came on")
		}
	})
}
