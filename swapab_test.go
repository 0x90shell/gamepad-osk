package main

import (
	"fmt"
	"strings"
	"testing"
)

func swapAB(on bool) GamepadConfig {
	cfg := DefaultConfig()
	cfg.Gamepad.SwapAB = on
	return cfg.Gamepad
}

// swap_ab: the button named a is the right one (BTN_EAST), b the bottom one, for every action.
func TestSwapABMovesActions(t *testing.T) {
	for _, swapXY := range []string{"false", "true"} {
		g := swapAB(true)
		g.SwapXY = swapXY
		m := BuildActionMap(g) // default press a, close b
		if m.BtnPress[BTN_EAST] != ActionPress || m.BtnPress[BTN_SOUTH] != ActionClose {
			t.Errorf("swap_xy=%s: east %v, south %v; want press on east, close on south",
				swapXY, m.BtnPress[BTN_EAST], m.BtnPress[BTN_SOUTH])
		}
		// x and y keep swap_xy's codes, in the table and in the actions
		want := buttonTable(swapXY == "true")
		got := padTable(g)
		for _, n := range []string{"x", "y", "lb", "rt"} {
			if got[n] != want[n] {
				t.Errorf("swap_xy=%s: %s = %+v, want %+v", swapXY, n, got[n], want[n])
			}
		}
		if m.BtnPress[want["x"].EvdevBtn] != ActionBackspace || m.BtnPress[want["y"].EvdevBtn] != ActionSpace {
			t.Errorf("swap_xy=%s: x %v, y %v; want backspace, space", swapXY,
				m.BtnPress[want["x"].EvdevBtn], m.BtnPress[want["y"].EvdevBtn])
		}
	}
	if m := BuildActionMap(swapAB(false)); m.BtnPress[BTN_SOUTH] != ActionPress || m.BtnPress[BTN_EAST] != ActionClose {
		t.Errorf("swap_ab off: south %v, east %v; want press, close", m.BtnPress[BTN_SOUTH], m.BtnPress[BTN_EAST])
	}
}

// The press button (hold timing, accent popup) follows swap_ab.
func TestSwapABPressButton(t *testing.T) {
	for on, want := range map[bool]uint16{false: BTN_SOUTH, true: BTN_EAST} {
		cfg := DefaultConfig()
		cfg.Gamepad.SwapAB = on
		gp := NewGamepadReader(cfg)
		gp.initButtonMap()
		if gp.pressBtn != want {
			t.Errorf("swap_ab=%v: press button %#x, want %#x", on, gp.pressBtn, want)
		}
	}
}

// Hints show where the button is: with swap_ab, a key on a shows the face-right glyph.
func TestSwapABMovesHints(t *testing.T) {
	plain := buttonTable(false)
	g := swapAB(true)
	g.Buttons.Enter = "a"
	glyphs := BuildKeyGlyphs(g)
	if glyphs[KEY_ENTER].Glyph != plain["b"].Glyph || glyphs[KEY_ENTER].Text != "A" {
		t.Errorf("enter on a, swap_ab: %+v, want the face-right glyph, text A", glyphs[KEY_ENTER])
	}
	if glyphs[KEY_BACKSPACE].Glyph != plain["x"].Glyph || glyphs[KEY_SPACE].Glyph != plain["y"].Glyph {
		t.Errorf("swap_ab moved x or y: backspace %+v, space %+v", glyphs[KEY_BACKSPACE], glyphs[KEY_SPACE])
	}
	h := BuildPopupHint(swapAB(true)) // press a, close b
	if len(h) != 3 || h[1].Glyph != plain["b"].Glyph || h[1].Text != "A" ||
		h[2].Glyph != plain["a"].Glyph || h[2].Text != "B" {
		t.Errorf("popup hint, swap_ab: %+v, want release A on face right, cancel B on face bottom", h)
	}
}

// Combos name buttons as printed: swap_ab never moves them, and x and y follow swap_xy only.
func TestSwapABKeepsCombos(t *testing.T) {
	for _, on := range []bool{false, true} {
		for _, swapXY := range []string{"false", "true"} {
			cfg := DefaultConfig()
			cfg.Gamepad.SwapAB, cfg.Gamepad.SwapXY = on, swapXY
			cfg.Gamepad.ToggleCombo = "a+b"
			gp := NewGamepadReader(cfg)
			if len(gp.comboButtons) != 2 || gp.comboButtons[0].BtnCodes[0] != BTN_SOUTH ||
				gp.comboButtons[1].BtnCodes[0] != BTN_EAST {
				t.Errorf("swap_ab=%v swap_xy=%s: combo a+b = %+v, want south then east", on, swapXY, gp.comboButtons)
			}
			cfg.Gamepad.ToggleCombo = "x+y"
			gp = NewGamepadReader(cfg)
			x, y := uint16(BTN_WEST), uint16(BTN_NORTH)
			if swapXY == "true" {
				x, y = y, x
			}
			if len(gp.comboButtons) != 2 || gp.comboButtons[0].BtnCodes[0] != x || gp.comboButtons[1].BtnCodes[0] != y {
				t.Errorf("swap_ab=%v swap_xy=%s: combo x+y = %+v, want %#x then %#x", on, swapXY, gp.comboButtons, x, y)
			}
		}
	}
}

func TestSwapABConfigRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Gamepad.SwapAB {
		t.Fatal("swap_ab is on by default")
	}
	for _, on := range []bool{true, false} {
		cfg.Gamepad.SwapAB = on
		var buf strings.Builder
		if err := writeINI(&buf, cfg); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("swap_ab = %v", on)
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
		back.Gamepad.SwapAB = !on
		if err := parseINI(strings.NewReader(buf.String()), &back); err != nil || back.Gamepad.SwapAB != on {
			t.Errorf("round trip of %v: swap_ab %v, err %v", on, back.Gamepad.SwapAB, err)
		}
	}
}
