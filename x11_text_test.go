package main

import (
	"encoding/binary"
	"io"
	"os"
	"os/exec"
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

func TestPressShortcut(t *testing.T) {
	old := x11KeyFor
	defer func() { x11KeyFor = old }()
	names := map[int]rune{KEY_Z: 'z', KEY_Y: 'y', KEY_X: 'x', KEY_A: 'a', KEY_C: 'c', KEY_V: 'v'}
	for _, tc := range []struct {
		name, display, wayland string
		code                   int
		moved                  bool
	}{
		{"undo", ":0", "", KEY_Z, true},
		{"redo", ":0", "", KEY_Y, true},
		{"cut", ":0", "", KEY_X, true},
		{"select all", ":0", "", KEY_A, true},
		{"copy", ":0", "", KEY_C, true},
		{"paste", ":0", "", KEY_V, true},
		{"not a letter", ":0", "", KEY_TAB, false},
		{"wayland", ":0", "wayland-0", KEY_Z, false},
		{"no display", "", "", KEY_Z, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DISPLAY", tc.display)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			x11KeyFor = func(device string, char rune, usual int) int {
				if device != uinputName || char != names[tc.code] || usual != tc.code {
					t.Errorf("asked for %q on %q, usual %d", char, device, usual)
				}
				return 100
			}
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			(&Injector{fd: w}).PressShortcut(tc.code, []int{KEY_LEFTCTRL})
			_ = w.Close()
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			var pressed []int
			for ; len(b) >= 24; b = b[24:] {
				if binary.LittleEndian.Uint16(b[16:]) == evKey && b[20] == 1 {
					pressed = append(pressed, int(binary.LittleEndian.Uint16(b[18:])))
				}
			}
			want := []int{KEY_LEFTCTRL, tc.code}
			if tc.moved {
				want[1] = 100
			}
			if !slices.Equal(pressed, want) {
				t.Errorf("pressed %v, want %v", pressed, want)
			}
		})
	}
}

// The six shortcut keys call PressShortcut, not PressKey.
func TestShortcutKeysFollowLayout(t *testing.T) {
	old := x11KeyFor
	defer func() { x11KeyFor = old }()
	t.Setenv("DISPLAY", ":0")
	t.Setenv("WAYLAND_DISPLAY", "")
	for _, tc := range []struct {
		label string
		state int // in comboStates
		char  rune
	}{{"Undo", 0, 'z'}, {"Redo", 0, 'y'}, {"Cut", 0, 'x'}, {"SelAll", 0, 'a'}, {"Paste", 0, 'v'}, {"Paste", 1, 'c'}} {
		var asked []rune
		x11KeyFor = func(_ string, char rune, usual int) int {
			asked = append(asked, char)
			return usual
		}
		comboRow(t, keyNames(), tc.state, tc.label)
		if !slices.Equal(asked, []rune{tc.char}) {
			t.Errorf("%s, %s: looked up %q, want %q", tc.label, comboStates[tc.state].name, asked, tc.char)
		}
	}
}

func TestFindX11Key(t *testing.T) {
	if _, err := exec.LookPath("setxkbmap"); err != nil {
		t.Skip("no setxkbmap")
	}
	x11Child(t, "TestFindX11Key", func(t *testing.T) {
		const keyboard = "Xvfb keyboard"
		for _, tc := range []struct {
			layout, variant string
			group           int
			want            map[rune]int // the rest stay at their US places
		}{
			{layout: "us"},
			{layout: "fr", want: map[rune]int{'z': KEY_W, 'a': KEY_Q}},
			{layout: "de", want: map[rune]int{'z': KEY_Y, 'y': KEY_Z}},
			{layout: "us", variant: "dvorak", want: map[rune]int{'z': KEY_SLASH, 'y': KEY_T, 'x': KEY_B, 'c': KEY_I, 'v': KEY_DOT}},
			{layout: "us,fr", variant: ",", want: map[rune]int{}},
			{layout: "us,fr", variant: ",", group: 1, want: map[rune]int{'z': KEY_W, 'a': KEY_Q}},
			// a has moved, and Tab has one group: reading a second one gives the a of fr from the next key
			{layout: "fr,tr", variant: ",f", group: 1, want: map[rune]int{'z': KEY_N, 'y': KEY_SEMICOLON, 'x': KEY_BACKSLASH, 'a': KEY_F, 'c': KEY_V, 'v': KEY_C}},
			{layout: "ru"},
			{layout: "ru,fr", variant: ",", want: map[rune]int{'z': KEY_W, 'a': KEY_Q}},
		} {
			out, err := exec.Command("setxkbmap", "-layout", tc.layout, "-variant", tc.variant).CombinedOutput() //nolint:gosec,noctx // from the table
			if err != nil {
				t.Fatalf("%s: %v\n%s", tc.layout, err, out)
			}
			testSetGroup(tc.group)
			for usual, char := range shortcutChars {
				want, ok := tc.want[char]
				if !ok {
					want = usual
				}
				if got := findX11Key(keyboard, char, usual); got != want {
					t.Errorf("%s %s, group %d: %q is on key %d, want %d", tc.layout, tc.variant, tc.group, char, got, want)
				}
			}
			testSetGroup(0)
		}
		// fr is still a layout here: only the refusals below keep the usual key
		if got := findX11Key(uinputName, 'z', KEY_Z); got != KEY_Z {
			t.Errorf("a server that does not read our keyboard: key %d", got)
		}
		if out, err := exec.Command("setxkbmap", "-layout", "us", "-variant", "").CombinedOutput(); err != nil { //nolint:noctx // a test
			t.Fatalf("%v\n%s", err, out)
		}
		testSetKey(KEY_1+8, 'z')
		if got := findX11Key(keyboard, 'z', KEY_Z); got != KEY_Z {
			t.Errorf("z on two keys: key %d, want the usual one", got)
		}
		if got := findX11Key(keyboard, 'z', KEY_X); got != KEY_1 {
			t.Errorf("the second z was not set: key %d", got)
		}
		t.Setenv("DISPLAY", ":9999")
		if got := findX11Key(keyboard, 'z', KEY_Z); got != KEY_Z {
			t.Errorf("no server: key %d", got)
		}
	})
}
