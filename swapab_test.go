package main

import (
	"strings"
	"testing"
)

func swapAB(setting string) GamepadConfig {
	cfg := DefaultConfig()
	cfg.Gamepad.SwapAB = setting
	return cfg.Gamepad
}

// swap_ab = true: a and b trade codes for every action; glyphs, x and y stay.
func TestSwapABMovesCodes(t *testing.T) {
	for _, swapXY := range []string{"false", "true"} {
		g := swapAB("true")
		g.SwapXY = swapXY
		m := BuildActionMap(g, true) // default press a, close b
		if m.BtnPress[BTN_EAST] != ActionPress || m.BtnPress[BTN_SOUTH] != ActionClose {
			t.Errorf("swap_xy=%s: east %v, south %v; want press on east, close on south",
				swapXY, m.BtnPress[BTN_EAST], m.BtnPress[BTN_SOUTH])
		}
		want := buttonTable(swapXY == "true")
		got := padTable(g)
		for _, n := range []string{"x", "y", "lb", "rt"} {
			if got[n] != want[n] {
				t.Errorf("swap_xy=%s: %s = %+v, want %+v", swapXY, n, got[n], want[n])
			}
		}
		if got["a"].Glyph != want["a"].Glyph || got["b"].Glyph != want["b"].Glyph {
			t.Errorf("swap_xy=%s: glyphs a %q, b %q moved with the codes", swapXY, got["a"].Glyph, got["b"].Glyph)
		}
	}
	for _, s := range []string{"auto", "false", ""} {
		if m := BuildActionMap(swapAB(s), true); m.BtnPress[BTN_SOUTH] != ActionPress || m.BtnPress[BTN_EAST] != ActionClose {
			t.Errorf("swap_ab %q: south %v, east %v; want press, close", s, m.BtnPress[BTN_SOUTH], m.BtnPress[BTN_EAST])
		}
	}
}

// Confirm on the right (Nintendo style) is press = b, close = a: actions,
// the press button and the hints move; combos keep naming places.
func TestConfirmOnRightByButtons(t *testing.T) {
	plain := buttonTable(false)
	cfg := DefaultConfig()
	cfg.Gamepad.Buttons.Press, cfg.Gamepad.Buttons.Close = "b", "a"
	cfg.Gamepad.ToggleCombo = "a+b"
	m := BuildActionMap(cfg.Gamepad, true)
	if m.BtnPress[BTN_EAST] != ActionPress || m.BtnPress[BTN_SOUTH] != ActionClose {
		t.Errorf("east %v, south %v; want press, close", m.BtnPress[BTN_EAST], m.BtnPress[BTN_SOUTH])
	}
	gp := NewGamepadReader(cfg)
	gp.initButtonMap()
	if gp.pressBtn != BTN_EAST {
		t.Errorf("press button %#x, want BTN_EAST", gp.pressBtn)
	}
	h := BuildPopupHint(cfg.Gamepad, "generic", ControllerProfiles[ProfileGeneric])
	if len(h) != 3 || h[1].Badge.Icon != plain["b"].Glyph || h[2].Badge.Icon != plain["a"].Glyph {
		t.Errorf("popup hint %+v, want release on face right, cancel on face bottom", h)
	}
	if len(gp.comboButtons) != 2 || gp.comboButtons[0].BtnCodes[0] != BTN_SOUTH || gp.comboButtons[1].BtnCodes[0] != BTN_EAST {
		t.Errorf("combo a+b = %+v, want south then east", gp.comboButtons)
	}
}

func TestSwapABConfigRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Gamepad.SwapAB != "auto" {
		t.Fatalf("default swap_ab %q, want auto", cfg.Gamepad.SwapAB)
	}
	for _, s := range []string{"true", "false", "auto"} {
		cfg.Gamepad.SwapAB = s
		var buf strings.Builder
		if err := writeINI(&buf, cfg); err != nil {
			t.Fatal(err)
		}
		want := "swap_ab = " + s
		found := false
		for l := range strings.SplitSeq(buf.String(), "\n") {
			if f := strings.Fields(strings.SplitN(l, "#", 2)[0]); strings.Join(f, " ") == want {
				found = true
			}
		}
		if !found {
			t.Errorf("saved config has no %q line:\n%s", want, buf.String())
		}
		back := DefaultConfig()
		back.Gamepad.SwapAB = "bogus"
		if err := parseINI(strings.NewReader(buf.String()), &back); err != nil || back.Gamepad.SwapAB != s {
			t.Errorf("round trip of %s: swap_ab %q, err %v", s, back.Gamepad.SwapAB, err)
		}
	}
}
