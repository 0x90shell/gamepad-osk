package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestTypeVirtualKeyboard(t *testing.T) {
	old := pressVirtualKey
	defer func() { pressVirtualKey = old }()
	for _, tc := range []struct {
		name, display string
		offered, want bool
		presses       int
	}{
		{"offered", "wayland-1", true, true, 1},
		{"not offered", "wayland-1", false, false, 1},
		{"x11 session", "", true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WAYLAND_DISPLAY", tc.display)
			presses := 0
			pressVirtualKey = func(keymap string, key int) bool {
				presses++
				if key != 183 || !strings.Contains(keymap, "key <FK13> { type=\"ONE_LEVEL\", [ U00E9 ] };") {
					t.Errorf("pressed %d in\n%s", key, keymap)
				}
				return tc.offered
			}
			if got := typeVirtualKeyboard(0xe9); got != tc.want {
				t.Errorf("typed %v, want %v", got, tc.want)
			}
			if presses != tc.presses {
				t.Errorf("%d presses, want %d", presses, tc.presses)
			}
		})
	}
}

// XWayland needs the modifier keys, and the F13 key code must give the character.
func TestAccentKeymap(t *testing.T) {
	xkbcomp, err := exec.LookPath("xkbcomp")
	if err != nil {
		t.Skip("no xkbcomp")
	}
	for cp, want := range map[int]string{0xe9: "eacute", 0xc9: "Eacute", 0xdf: "ssharp", 0x151: "U0151", 0x20ac: "U20AC"} {
		cmd := exec.Command(xkbcomp, "-w", "0", "-xkb", "-", "-") //nolint:gosec,noctx // a test tool
		cmd.Stdin = strings.NewReader(accentKeymap(cp))
		b, err := cmd.Output()
		if err != nil {
			t.Fatalf("%#x: %v", cp, err)
		}
		out := string(b)
		for _, part := range []string{"<FK13> = 191;", "modifier_map Shift {", "modifier_map Control {"} {
			if !strings.Contains(out, part) {
				t.Errorf("%#x: no %q in the compiled keymap", cp, part)
			}
		}
		_, key, _ := strings.Cut(out, "key <FK13> {")
		key, _, _ = strings.Cut(key, "};")
		if !strings.Contains(key, " "+want+" ") {
			t.Errorf("%#x: F13 is %q, want %s", cp, key, want)
		}
	}
}
