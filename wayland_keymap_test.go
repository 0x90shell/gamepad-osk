package main

import (
	"encoding/binary"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

// usualKeys are the US places of the shortcut row's letters, changed by moved.
func usualKeys(moved map[rune]int) map[rune]int {
	keys := map[rune]int{}
	for code, char := range shortcutChars {
		keys[char] = code
	}
	maps.Copy(keys, moved)
	return keys
}

func noLayout() int { return -1 }

func TestKeymapKeyFor(t *testing.T) {
	const codes = `xkb_keycodes "x" { minimum = 8; <AD06> = 29; <AB01> = 52; <AE01> = 10; <CAPS> = 66; alias <LatZ> = <AB01>; };
xkb_compat "x" { interpret Shift_L { action= SetMods(modifiers=Shift); }; };
`
	for _, tc := range []struct {
		name, symbols string
		want          int // for z
	}{
		{"one layout", `key <AD06> { [ z, Z ] }; key <AB01> { [ y, Y ] };`, KEY_Y},
		{"two that agree", `key <AD06> { symbols[1]= [ z, Z ], symbols[2]= [ z, Z ] };`, KEY_Y},
		{"two that differ", `key <AD06> { symbols[1]= [ z, Z ], symbols[2]= [ y, Y ] };
			key <AB01> { symbols[1]= [ y, Y ], symbols[2]= [ z, Z ] };`, KEY_Z},
		{"older names", `key <AD06> { symbols[Group1]= [ z, Z ], symbols[Group2]= [ z, Z ] };`, KEY_Y},
		{"one without z", `key <AD06> { symbols[1]= [ z, Z ], symbols[2]= [ Cyrillic_en, Cyrillic_EN ] };`, KEY_Y},
		{"none has z", `key <AD06> { [ Cyrillic_en, Cyrillic_EN ] };`, KEY_Z},
		{"types and actions", `key <AD06> { type= "ALPHABETIC", repeat= Yes, [ z, Z ] };
			key <CAPS> { type[1]= "ONE_LEVEL", symbols[1]= [ Caps_Lock ], actions[1]= [ z ] };`, KEY_Y},
		{"several symbols", "key <AE01> {\n\tsymbols[1]= [ { a, z }, z ]\n};\nkey <AD06> { [ z ] };", KEY_Y},
		{"only with shift", `key <AD06> { [ y, z ] };`, KEY_Z},
		{"on two keys, one the usual", `key <AD06> { [ z ] }; key <AB01> { [ z ] };`, KEY_Z},
		{"on two keys", `key <AD06> { [ z ] }; key <AE01> { [ z ] };`, KEY_1},
		{"a key with fewer layouts", `key <AD06> { [ z ] }; key <AE01> { symbols[1]= [ a ], symbols[2]= [ b ] };`, KEY_Y},
		{"one layout, then a later key", `key <AD06> { [ z ] }; key <CAPS> { symbols[1]= [ a ], symbols[2]= [ z ] };`, KEY_Y},
		{"hex", `key <AD06> {	[ 0x7a, 0x5a ] }; key <AB01> { [ 0x79, 0x59 ] };`, KEY_Y},
		{"hex Unicode", `key <AD06> { symbols[1]= [ 0x100007a ], symbols[2]= [ 0x6d9 ] };`, KEY_Y},
		{"unknown key", `key <AC99> { [ z ] };`, KEY_Z},
		{"empty", ``, KEY_Z},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := keymapKeyFor(codes+`xkb_symbols "x" { `+tc.symbols+" };", 'z', KEY_Z, noLayout); got != tc.want {
				t.Errorf("z on %d, want %d", got, tc.want)
			}
		})
	}
	if got := keymapKeyFor("", 'z', KEY_Z, noLayout); got != KEY_Z {
		t.Errorf("no keymap: %d, want %d", got, KEY_Z)
	}
}

// The desktop is asked only when the layouts differ, and its answer decides.
func TestKeymapLayoutInUse(t *testing.T) {
	const codes = `<AD06> = 29; <AB01> = 52; <AE01> = 10; `
	const german = codes + `key <AD06> { symbols[1]= [ y ], symbols[2]= [ Cyrillic_en ], symbols[3]= [ z ] };
		key <AB01> { symbols[1]= [ z ], symbols[2]= [ Cyrillic_ya ], symbols[3]= [ y ] };`
	const germanFirst = codes + `key <AD06> { symbols[1]= [ z ], symbols[2]= [ Cyrillic_en ], symbols[3]= [ y ] };
		key <AB01> { symbols[1]= [ y ], symbols[2]= [ Cyrillic_ya ], symbols[3]= [ z ] };`
	const alike = codes + `key <AD06> { symbols[1]= [ z ], symbols[2]= [ z ] };`
	for _, tc := range []struct {
		name, keymap       string
		layout, want, asks int
	}{
		{"US in use", german, 0, KEY_Z, 1},
		{"German in use", german, 2, KEY_Y, 1},
		{"Russian in use", german, 1, KEY_Z, 1},
		{"no answer", german, -1, KEY_Z, 1},
		{"no such layout", germanFirst, 3, KEY_Z, 1},
		{"Russian in use, German first", germanFirst, 1, KEY_Y, 1},
		{"layouts agree", alike, 0, KEY_Y, 0},
		{"no keymap", "", 0, KEY_Z, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asks := 0
			got := keymapKeyFor(tc.keymap, 'z', KEY_Z, func() int { asks++; return tc.layout })
			if got != tc.want || asks != tc.asks {
				t.Errorf("z on %d after %d questions, want %d after %d", got, asks, tc.want, tc.asks)
			}
		})
	}
}

// Compositors send the form without --pretty: hex keysyms in newer versions of libxkbcommon.
func TestRealKeymaps(t *testing.T) {
	xkbcli, err := exec.LookPath("xkbcli")
	if err != nil {
		t.Skip("no xkbcli")
	}
	for _, tc := range []struct {
		layout, variant string
		want            map[rune]int // the rest stay at their US places
	}{
		{layout: "us"},
		{layout: "fr", want: map[rune]int{'z': KEY_W, 'a': KEY_Q}},
		{layout: "de", want: map[rune]int{'z': KEY_Y, 'y': KEY_Z}},
		{layout: "us", variant: "dvorak", want: map[rune]int{'z': KEY_SLASH, 'y': KEY_T, 'x': KEY_B, 'c': KEY_I, 'v': KEY_DOT}},
		{layout: "ru"},
		{layout: "fr,ru", variant: ",", want: map[rune]int{'z': KEY_W, 'a': KEY_Q}},
		{layout: "us,fr", variant: ","},
	} {
		t.Run(tc.layout+tc.variant, func(t *testing.T) {
			args := []string{"compile-keymap", "--layout", tc.layout, "--variant", tc.variant}
			for i, form := range [][]string{args, append(slices.Clone(args), "--no-pretty")} {
				keymap, err := exec.Command(xkbcli, form...).Output() //nolint:gosec,noctx // a test tool
				if err != nil && i == 0 {
					t.Fatalf("xkbcli %v: %v", form, err)
				}
				if err != nil {
					t.Logf("xkbcli %v: %v", form, err) // older versions have no --no-pretty
					continue
				}
				for char, want := range usualKeys(tc.want) {
					if got := keymapKeyFor(string(keymap), char, usualKeys(nil)[char], noLayout); got != want {
						t.Errorf("%v: %c on %d, want %d", form, char, got, want)
					}
				}
			}
		})
	}
}

// Ctrl goes down before the keymap is read, so the compositor gives the one of our keyboard.
func TestPressShortcutWayland(t *testing.T) {
	old := waylandKeymap
	defer func() { waylandKeymap = old }()
	t.Setenv("DISPLAY", ":0")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	waylandKeymap = func() string {
		_ = r.SetReadDeadline(time.Now().Add(time.Second))
		defer func() { _ = r.SetReadDeadline(time.Time{}) }()
		var b [48]byte // Ctrl and its sync
		if _, err := io.ReadFull(r, b[:]); err != nil {
			t.Fatal(err)
		}
		if code := binary.LittleEndian.Uint16(b[18:]); code != KEY_LEFTCTRL || b[20] != 1 || binary.LittleEndian.Uint16(b[40:]) != evSyn {
			t.Errorf("before the keymap: % x", b)
		}
		return `<AD06> = 29; key <AD06> { [ z, Z ] };`
	}
	(&Injector{fd: w}).PressShortcut(KEY_Z, []int{KEY_LEFTCTRL})
	_ = w.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	var keys [][2]int
	for ; len(b) >= 24; b = b[24:] {
		if binary.LittleEndian.Uint16(b[16:]) == evKey {
			keys = append(keys, [2]int{int(binary.LittleEndian.Uint16(b[18:])), int(b[20])})
		}
	}
	if want := [][2]int{{KEY_LEFTCTRL, 1}, {KEY_Y, 1}, {KEY_Y, 0}, {KEY_LEFTCTRL, 0}}; !slices.Equal(keys, want) {
		t.Errorf("sent %v, want %v", keys, want)
	}
}
