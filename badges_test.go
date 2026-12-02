package main

import (
	"reflect"
	"testing"
)

// key_hints = badge: each key with a button of its own shows the name the
// pad prints for that place, in the brand colour where the profile has one.
func TestKeyBadgesPerProfile(t *testing.T) {
	g := DefaultConfig().Gamepad // backspace = x, space = y, enter = rt, shift = lt, caps on l3
	want := map[string]map[int]KeyBadge{
		ProfileXbox: {
			KEY_BACKSPACE: {"X", c(0, 110, 220)}, KEY_SPACE: {"Y", c(232, 170, 0)}, KEY_ENTER: {"RT", Color{}},
			KEY_LEFTSHIFT: {"LT", Color{}}, KEY_RIGHTSHIFT: {"LT", Color{}}, KEY_CAPSLOCK: {"LS", Color{}},
		},
		ProfilePlayStation: {
			KEY_BACKSPACE: {"□", c(210, 90, 190)}, KEY_SPACE: {"△", c(30, 170, 140)}, KEY_ENTER: {"R2", Color{}},
			KEY_LEFTSHIFT: {"L2", Color{}}, KEY_RIGHTSHIFT: {"L2", Color{}}, KEY_CAPSLOCK: {"L3", Color{}},
		},
		// Nintendo prints Y on the left and X on top
		ProfileNintendo: {
			KEY_BACKSPACE: {"Y", Color{}}, KEY_SPACE: {"X", Color{}}, KEY_ENTER: {"ZR", Color{}},
			KEY_LEFTSHIFT: {"ZL", Color{}}, KEY_RIGHTSHIFT: {"ZL", Color{}}, KEY_CAPSLOCK: {"LS", Color{}},
		},
		ProfileGeneric: {
			KEY_BACKSPACE: {"X", Color{}}, KEY_SPACE: {"Y", Color{}}, KEY_ENTER: {"RT", Color{}},
			KEY_LEFTSHIFT: {"LT", Color{}}, KEY_RIGHTSHIFT: {"LT", Color{}}, KEY_CAPSLOCK: {"L3", Color{}},
		},
	}
	for id, w := range want {
		if got := BuildKeyBadges(g, "badge", ControllerProfiles[id]); !reflect.DeepEqual(got, w) {
			t.Errorf("%s: %v, want %v", id, got, w)
		}
	}
}

func TestKeyBadgesFollowRemapNotSwap(t *testing.T) {
	cfg := DefaultConfig()
	b := &cfg.Gamepad.Buttons
	b.Backspace, b.Space, b.Enter, b.Shift = "lb", "rb", "select", "y"
	cfg.Gamepad.MouseStick = "left"
	xbox := ControllerProfiles[ProfileXbox]
	want := map[int]string{KEY_BACKSPACE: "LB", KEY_SPACE: "RB", KEY_ENTER: "View",
		KEY_LEFTSHIFT: "Y", KEY_RIGHTSHIFT: "Y", KEY_CAPSLOCK: "RS"}
	base := BuildKeyBadges(cfg.Gamepad, "badge", xbox)
	for code, label := range want {
		if base[code].Label != label {
			t.Errorf("key %d: %q, want %q", code, base[code].Label, label)
		}
	}
	// the driver fixes trade codes; a badge names a place and stays
	cfg.Gamepad.SwapXY, cfg.Gamepad.SwapAB = "true", "true"
	if got := BuildKeyBadges(cfg.Gamepad, "badge", xbox); !reflect.DeepEqual(got, base) {
		t.Errorf("swap_xy and swap_ab moved the badges: %v, want %v", got, base)
	}
}

// A key shows a glyph or a badge, never both: badge leaves the glyphs only the gear.
func TestKeyHintsBadgeOrGlyph(t *testing.T) {
	g := DefaultConfig().Gamepad
	xbox := ControllerProfiles[ProfileXbox]
	for _, h := range []string{"glyph", "off"} {
		if b := BuildKeyBadges(g, h, xbox); b != nil {
			t.Errorf("%s: badges %v, want none", h, b)
		}
	}
	glyphs := BuildKeyHints(g, "badge")
	if len(glyphs) != 1 || glyphs[0].Glyph != "⚙" {
		t.Errorf("badge: glyphs %+v, want only the gear", glyphs)
	}
	if len(BuildKeyBadges(g, "badge", xbox)) != 6 {
		t.Error("badge: want six badges")
	}
}

// L05b: a reconnect to another pad brings that pad's names, in a new frame.
func TestReconnectRenamesBadges(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.config.Theme.KeyHints = "badge"
	app.kb.Badges = BuildKeyBadges(app.config.Gamepad, "badge", ControllerProfiles[ProfileXbox])
	l.pad.fd, l.pad.reconnectOK, l.pad.profile = -1, true, ProfilePlayStation
	app.ui = queuedUI{app} // as when running: a flash alone publishes no frame
	l.advance(2000)
	app.checkReconnect()
	if !app.frameDirty {
		t.Error("no new frame after the reconnect: main keeps drawing the old names")
	}
	if got := app.kb.Badges[KEY_BACKSPACE].Label; got != "□" {
		t.Errorf("after a reconnect to a PlayStation pad, Backspace shows %q, want the square", got)
	}
}

// Every theme, every key fill a badge can sit on (plain, modifier, armed,
// cursor, blink), every chip: the chip stands out from the key or has an
// outline that does, and its text is readable on it.
func TestBadgeColorsReadable(t *testing.T) {
	var chips []KeyBadge
	chips = append(chips, KeyBadge{Label: "LT"})
	for _, p := range ControllerProfiles {
		for _, col := range p.Colors {
			chips = append(chips, KeyBadge{Label: "A", Color: col})
		}
	}
	for name, th := range Themes {
		for _, keyBg := range []Color{th.KeyBg, th.ModifierBg, th.ModifierActiveBg, th.HighlightBg, flashColor(th)} {
			for _, b := range chips {
				chip, text, outline := badgeColors(b, keyBg, th)
				if b.Color.A > 0 && chip != b.Color {
					t.Errorf("%s: brand chip %v drawn as %v", name, b.Color, chip)
				}
				edge := chip
				if outline.A > 0 {
					edge = outline
				}
				if contrastRatio(edge, keyBg) < badgeMinContrast {
					t.Errorf("%s: chip %v on key %v: contrast %.2f", name, edge, keyBg, contrastRatio(edge, keyBg))
				}
				// a neutral chip keeps a theme fill whenever one stands out
				fits := max(contrastRatio(th.KeyBg, keyBg), contrastRatio(th.ModifierBg, keyBg)) >= badgeMinContrast
				if b.Color.A == 0 && fits && chip != th.KeyBg && chip != th.ModifierBg {
					t.Errorf("%s: neutral chip on key %v is %v, want the key or modifier fill", name, keyBg, chip)
				}
				if contrastRatio(text, chip) < minTextContrast {
					t.Errorf("%s: text %v on chip %v: contrast %.2f", name, text, chip, contrastRatio(text, chip))
				}
			}
		}
	}
}

// A chip never runs past its key, and a name is shown whole or not at all.
func TestFitBadge(t *testing.T) {
	for _, c := range []struct {
		tw, h, maxW, want int32
		ok                bool
	}{
		{20, 16, 100, 30, true}, // text + h/2+2 padding
		{10, 30, 100, 30, true}, // a short name gets a round chip, as wide as high
		{50, 16, 60, 60, true},  // fits exactly
		{50, 16, 59, 60, false}, // one pixel short: no chip, not a cut name
	} {
		if w, ok := fitBadge(c.tw, c.h, c.maxW); w != c.want || ok != c.ok {
			t.Errorf("fitBadge(%d, %d, %d) = %d, %v; want %d, %v", c.tw, c.h, c.maxW, w, ok, c.want, c.ok)
		}
	}
}
