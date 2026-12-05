package main

import (
	"reflect"
	"testing"
)

// key_hints = text: each key with a button of its own shows the name the
// pad prints for that place, in the theme's colours.
func TestKeyTextPerProfile(t *testing.T) {
	g := DefaultConfig().Gamepad  // backspace = x, space = y, enter = rt, shift = lt, caps on l3
	want := map[string][6]string{ // Backspace, Space, Enter, left and right Shift, Caps
		ProfileXbox:        {"X", "Y", "RT", "LT", "LT", "LS"},
		ProfilePlayStation: {"□", "△", "R2", "L2", "L2", "L3"},
		ProfileNintendo:    {"Y", "X", "ZR", "ZL", "ZL", "LS"}, // Y on the left, X on top
		ProfileGeneric:     {"X", "Y", "RT", "LT", "LT", "L3"},
	}
	for id, w := range want {
		got := BuildKeyBadges(g, "text", ControllerProfiles[id])
		for i, code := range []int{KEY_BACKSPACE, KEY_SPACE, KEY_ENTER, KEY_LEFTSHIFT, KEY_RIGHTSHIFT, KEY_CAPSLOCK} {
			if got[code] != (KeyBadge{Label: w[i]}) {
				t.Errorf("%s key %d: %+v, want the name %q in theme colours", id, code, got[code], w[i])
			}
		}
	}
}

// key_hints = pad_color: the pad's own icons, in brand colours where it has
// them; a pad without a known ID gets the generic glyphs. pad is the same in
// the theme's glyph colour.
func TestKeyPadIcons(t *testing.T) {
	g := DefaultConfig().Gamepad
	gen := BuildKeyGlyphs(g)
	type ic struct {
		icon  string
		color Color
	}
	want := map[string][6]ic{ // Backspace, Space, Enter, left and right Shift, Caps
		ProfileXbox: {{"\u21d0", c(0, 110, 220)}, {"\u21d1", c(232, 170, 0)}, {"\u21dd", Color{}},
			{"\u21dc", Color{}}, {"\u21dc", Color{}}, {"\u21ba", Color{}}},
		ProfilePlayStation: {{"\u21e0", c(210, 90, 190)}, {"\u21e1", c(30, 170, 140)}, {"\u21b3", Color{}},
			{"\u21b2", Color{}}, {"\u21b2", Color{}}, {"\u21ef", Color{}}},
		ProfileNintendo: {{"\u21d1", Color{}}, {"\u21d0", Color{}}, {"\u219b", Color{}},
			{"\u219a", Color{}}, {"\u219a", Color{}}, {"\u21ba", Color{}}},
		ProfileGeneric: {{gen[KEY_BACKSPACE].Glyph, Color{}}, {gen[KEY_SPACE].Glyph, Color{}}, {gen[KEY_ENTER].Glyph, Color{}},
			{gen[KEY_LEFTSHIFT].Glyph, Color{}}, {gen[KEY_RIGHTSHIFT].Glyph, Color{}}, {gen[KEY_CAPSLOCK].Glyph, Color{}}},
	}
	for id, w := range want {
		got := BuildKeyBadges(g, "pad_color", ControllerProfiles[id])
		plain := BuildKeyBadges(g, "pad", ControllerProfiles[id])
		for i, code := range []int{KEY_BACKSPACE, KEY_SPACE, KEY_ENTER, KEY_LEFTSHIFT, KEY_RIGHTSHIFT, KEY_CAPSLOCK} {
			if got[code].Icon != w[i].icon || got[code].Color != w[i].color {
				t.Errorf("%s key %d: icon %q colour %v, want %q %v", id, code, got[code].Icon, got[code].Color, w[i].icon, w[i].color)
			}
			if plain[code] != (KeyBadge{Label: got[code].Label, Icon: got[code].Icon}) {
				t.Errorf("%s key %d: pad %+v, want pad_color's icon with no colour", id, code, plain[code])
			}
			if got[code].Label == "" {
				t.Errorf("%s key %d: no name for the chip drawn without Promptfont", id, code)
			}
		}
	}
	// every name a known pad prints has an icon
	for id, p := range ControllerProfiles {
		if id == ProfileGeneric {
			continue
		}
		for button, label := range p.Labels {
			if _, ok := padIcons[label]; !ok {
				t.Errorf("%s: no icon for %s (%q)", id, button, label)
			}
		}
	}
	// a key on the d-pad or the guide button still gets an icon, not a chip
	d := DefaultConfig().Gamepad
	d.Buttons.Backspace, d.Buttons.Space = "dpad_left", "guide"
	for _, id := range []string{ProfileXbox, ProfilePlayStation, ProfileNintendo, ProfileGeneric} {
		got := BuildKeyBadges(d, "pad", ControllerProfiles[id])
		if got[KEY_BACKSPACE].Icon != "\u219e" {
			t.Errorf("%s: Backspace on dpad_left shows %q, want the d-pad icon", id, got[KEY_BACKSPACE].Icon)
		}
		if id != ProfileGeneric && got[KEY_SPACE].Icon == "" {
			t.Errorf("%s: Space on guide has no icon", id)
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
	for _, h := range []string{"pad", "pad_color", "text"} {
		base := BuildKeyBadges(cfg.Gamepad, h, xbox)
		for code, label := range want {
			if base[code].Label != label {
				t.Errorf("%s key %d: %q, want %q", h, code, base[code].Label, label)
			}
		}
		// the driver fixes trade codes; a badge names a place and stays
		swapped := cfg
		swapped.Gamepad.SwapXY, swapped.Gamepad.SwapAB = "true", "true"
		if got := BuildKeyBadges(swapped.Gamepad, h, xbox); !reflect.DeepEqual(got, base) {
			t.Errorf("%s: swap_xy and swap_ab moved the badges: %v, want %v", h, got, base)
		}
	}
}

// A key shows a generic glyph or a badge, never both: pad and text leave the
// glyphs only the gear, and generic and off have no badges.
func TestKeyHintsBadgeOrGlyph(t *testing.T) {
	g := DefaultConfig().Gamepad
	xbox := ControllerProfiles[ProfileXbox]
	for _, h := range []string{"generic", "off"} {
		if b := BuildKeyBadges(g, h, xbox); b != nil {
			t.Errorf("%s: badges %v, want none", h, b)
		}
	}
	for _, h := range []string{"pad", "pad_color", "text"} {
		glyphs := BuildKeyHints(g, h)
		if len(glyphs) != 1 || glyphs[0].Glyph != "⚙" {
			t.Errorf("%s: glyphs %+v, want only the gear", h, glyphs)
		}
		if len(BuildKeyBadges(g, h, xbox)) != 6 {
			t.Errorf("%s: want six badges", h)
		}
	}
}

// L05b: a reconnect to another pad brings that pad's names, in a new frame.
func TestReconnectRenamesBadges(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.config.Theme.KeyHints = "pad_color"
	app.config.Theme.Legend = true
	app.kb.Badges = BuildKeyBadges(app.config.Gamepad, "pad_color", ControllerProfiles[ProfileXbox])
	app.kb.Legend = BuildLegend(app.config, "pad_color", ControllerProfiles[ProfileXbox], false, bothSticks)
	l.pad.fd, l.pad.reconnectOK, l.pad.profile = -1, true, ProfilePlayStation
	l.pad.sticks = &padSticks{left: true} // no right stick: the mouse goes
	app.ui = queuedUI{app}                // as when running: a flash alone publishes no frame
	l.advance(2000)
	app.checkReconnect()
	if !app.frameDirty {
		t.Error("no new frame after the reconnect: main keeps drawing the old names")
	}
	if got := app.kb.Badges[KEY_BACKSPACE].Icon; got != "\u21e0" {
		t.Errorf("after a reconnect to a PlayStation pad, Backspace shows %q, want the square", got)
	}
	if it, _ := legendItem(app.kb.Legend, "Type"); it.Chips[0].Label != "✕" {
		t.Errorf("after a reconnect to a PlayStation pad, the legend types with %+v, want the cross", it.Chips)
	}
	if _, ok := legendItem(app.kb.Legend, "Mouse"); ok {
		t.Error("after a reconnect to a pad without a right stick, the legend still lists Mouse")
	}
	if app.kb.PopupHint[1].Badge.Label != "✕" || app.kb.SuperHint[0].Badge.Label != "✕" {
		t.Errorf("after a reconnect to a PlayStation pad, the hints type with %+v and %+v, want the cross",
			app.kb.PopupHint[1].Badge, app.kb.SuperHint[0].Badge)
	}
}

// The hints on a DualSense: pad icons with key_hints = off (the hint stays:
// it is the only place that says how to cancel), names without icons with
// text.
func TestHintsOffAndText(t *testing.T) {
	cfg, p := DefaultConfig(), ControllerProfiles[ProfilePlayStation]
	off := BuildPopupHint(cfg.Gamepad, "off", p)
	if len(off) != 3 || off[1].Badge.Icon != padIcons["✕"] || off[2].Badge.Icon != padIcons["○"] {
		t.Errorf("off: hint %+v, want the cross and circle icons", off)
	}
	text := BuildPopupHint(cfg.Gamepad, "text", p)
	if len(text) != 3 || text[1].Badge != (KeyBadge{Label: "✕"}) || text[2].Badge != (KeyBadge{Label: "○"}) {
		t.Errorf("text: hint %+v, want the cross and circle names, no icons", text)
	}
}

// 3.9: the status bar hints show the buttons as the legend does, in every
// profile and key_hints style (off included: the hint is the only place that
// says how to cancel), through remaps and swap_ab.
func TestHintsMatchLegend(t *testing.T) {
	cfg := DefaultConfig()
	for _, swap := range []string{"false", "true"} {
		for _, press := range []string{"a", "x"} {
			cfg.Gamepad.SwapAB, cfg.Gamepad.Buttons.Press = swap, press
			for id, p := range ControllerProfiles {
				for _, hints := range []string{"pad", "pad_color", "generic", "text", "off"} {
					legend := BuildLegend(cfg, hints, p, false, bothSticks)
					typeIt, _ := legendItem(legend, "Type")
					closeIt, _ := legendItem(legend, "Close")
					popup := BuildPopupHint(cfg.Gamepad, hints, p)
					super := BuildSuperHint(cfg.Gamepad, hints, p)
					name := id + " " + hints + " swap_ab " + swap + " press " + press
					if len(popup) != 3 || popup[1].Badge != typeIt.Chips[0] || popup[2].Badge != closeIt.Chips[0] {
						t.Errorf("%s: popup hint %+v, legend type %+v and close %+v", name, popup, typeIt.Chips, closeIt.Chips)
					}
					if len(super) != 1 || super[0].Badge != typeIt.Chips[0] {
						t.Errorf("%s: Super hint %+v, legend type %+v", name, super, typeIt.Chips)
					}
				}
			}
		}
	}
}

// A pad icon keeps its brand colour where it stands out from the key, and
// otherwise takes the theme's glyph colour like a generic glyph.
func TestIconColor(t *testing.T) {
	for name, th := range Themes {
		for _, keyBg := range []Color{th.KeyBg, th.ModifierBg, th.ModifierActiveBg, th.HighlightBg, flashColor(th), th.Bg} {
			if got := iconColor(KeyBadge{Icon: "x"}, keyBg, th); got != th.GlyphColor {
				t.Errorf("%s: icon without a brand colour is %v, want the glyph colour", name, got)
			}
			for _, p := range ControllerProfiles {
				for _, col := range p.Colors {
					got := iconColor(KeyBadge{Icon: "x", Color: col}, keyBg, th)
					if stands := contrastRatio(col, keyBg) >= iconMinContrast; stands && got != col || !stands && got != th.GlyphColor {
						t.Errorf("%s: brand %v on key %v drawn %v", name, col, keyBg, got)
					}
				}
			}
		}
	}
}

// Every theme, every key fill a badge can sit on (plain, modifier, armed,
// cursor, blink; the window behind the legend), every chip: the chip stands out from the key or has an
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
		for _, keyBg := range []Color{th.KeyBg, th.ModifierBg, th.ModifierActiveBg, th.HighlightBg, flashColor(th), th.Bg} {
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
		{20, 16, 100, 27, true}, // text + h/3+2 padding
		{4, 30, 100, 22, true},  // a short name: 3/4 as wide as high
		{50, 16, 57, 57, true},  // fits exactly
		{50, 16, 56, 57, false}, // one pixel short: no chip, not a cut name
	} {
		if w, ok := fitBadge(c.tw, c.h, c.maxW); w != c.want || ok != c.ok {
			t.Errorf("fitBadge(%d, %d, %d) = %d, %v; want %d, %v", c.tw, c.h, c.maxW, w, ok, c.want, c.ok)
		}
	}
}

// Each generation shows the Select and Start its pad prints, with that
// button's icon; the DualSense's Create has none and shows Share's.
func TestGenerationSelectStart(t *testing.T) {
	g := DefaultConfig().Gamepad
	g.Buttons.Backspace, g.Buttons.Space = "select", "start"
	for _, c := range []struct {
		id, family, sel, start, selIcon, startIcon string
	}{
		{ProfileXbox, ProfileXbox, "View", "Menu", "\u21fa", "\u21fb"},
		{ProfileXbox360, ProfileXbox, "Back", "Start", "\u21ff", "\u21f8"},
		{ProfilePlayStation, ProfilePlayStation, "Create", "Options", "\u21e6", "\u21e8"},
		{ProfilePS4, ProfilePlayStation, "Share", "Options", "\u21e6", "\u21e8"},
		{ProfilePS3, ProfilePlayStation, "Select", "Start", "\u21f7", "\u21f8"},
	} {
		p := ControllerProfiles[c.id]
		b := BuildKeyBadges(g, "pad", p)
		if b[KEY_BACKSPACE] != (KeyBadge{Label: c.sel, Icon: c.selIcon}) || b[KEY_SPACE] != (KeyBadge{Label: c.start, Icon: c.startIcon}) {
			t.Errorf("%s: select %+v, start %+v; want %s %q, %s %q", c.id, b[KEY_BACKSPACE], b[KEY_SPACE], c.sel, c.selIcon, c.start, c.startIcon)
		}
		// everything else is the family's
		family := ControllerProfiles[c.family]
		if !reflect.DeepEqual(p.Colors, family.Colors) {
			t.Errorf("%s: colours differ from %s", c.id, c.family)
		}
		for button, label := range family.Labels {
			if button != "select" && button != "start" && p.Labels[button] != label {
				t.Errorf("%s: %s prints %q, want %s's %q", c.id, button, p.Labels[button], c.family, label)
			}
		}
	}
}

// The legend's text, + and / are drawn in KeyText on the window background.
func TestLegendTextReadable(t *testing.T) {
	for name, th := range Themes {
		if r := contrastRatio(th.KeyText, th.Bg); r < minTextContrast {
			t.Errorf("%s: legend text contrast %.2f, want at least %.1f", name, r, minTextContrast)
		}
	}
}

// #20: Caps Lock shows no button on a pad without its stick, in every style,
// and the Theme key keeps its gear.
func TestPadMarksCapsStick(t *testing.T) {
	for _, hints := range []string{"pad", "pad_color", "text", "generic"} {
		for _, tc := range []struct {
			name       string
			mouseStick string
			sticks     padSticks
			caps       bool
		}{
			{"both", "right", bothSticks, true},
			{"none", "right", padSticks{}, false},
			{"right only", "right", padSticks{right: true}, false},
			{"left only", "right", padSticks{left: true}, true},
			{"mouse left, right only", "left", padSticks{right: true}, true},
			{"mouse left, left only", "left", padSticks{left: true}, false},
		} {
			cfg := DefaultConfig()
			cfg.Theme.KeyHints, cfg.Gamepad.MouseStick, cfg.Theme.Legend = hints, tc.mouseStick, true
			kb := NewKeyboardState(LayoutQWERTY)
			padMarks(kb, cfg, ControllerProfiles[ProfileXbox], tc.sticks, false)
			_, badge := kb.Badges[KEY_CAPSLOCK]
			_, glyph := kb.Glyphs[KEY_CAPSLOCK]
			// generic draws glyphs, the other styles badges
			wantBadge, wantGlyph := tc.caps && hints != "generic", tc.caps && hints == "generic"
			if badge != wantBadge || glyph != wantGlyph {
				t.Errorf("%s %s: Caps badge %v glyph %v, want %v and %v", hints, tc.name, badge, glyph, wantBadge, wantGlyph)
			}
			if _, ok := kb.Glyphs[0]; !ok {
				t.Errorf("%s %s: no Theme gear", hints, tc.name)
			}
			_, bksp := kb.Badges[KEY_BACKSPACE]
			_, bkspGlyph := kb.Glyphs[KEY_BACKSPACE]
			if bksp == (hints == "generic") || bkspGlyph != (hints == "generic") {
				t.Errorf("%s %s: Backspace badge %v glyph %v, want its button either way", hints, tc.name, bksp, bkspGlyph)
			}
			if len(kb.PopupHint) != 3 || len(kb.SuperHint) != 1 {
				t.Errorf("%s %s: hints %+v and %+v", hints, tc.name, kb.PopupHint, kb.SuperHint)
			}
			// the legend follows the same sticks: Mouse only with the mouse stick
			mouseStick := tc.sticks.right
			if tc.mouseStick == "left" {
				mouseStick = tc.sticks.left
			}
			if _, ok := legendItem(kb.Legend, "Mouse"); ok != mouseStick {
				t.Errorf("%s %s: legend Mouse %v, want %v", hints, tc.name, ok, mouseStick)
			}
		}
	}
}

// The marks name places, not codes: swap_xy and swap_ab (set per pad on
// open) leave them alone, so a reconnect can build them from the config.
func TestPadMarksIgnoreSwaps(t *testing.T) {
	for _, hints := range []string{"pad", "pad_color", "text", "generic", "off"} {
		cfg := DefaultConfig()
		cfg.Theme.KeyHints, cfg.Theme.Legend = hints, true
		plain := NewKeyboardState(LayoutQWERTY)
		padMarks(plain, cfg, ControllerProfiles[ProfileXbox], bothSticks, false)
		cfg.Gamepad.SwapXY, cfg.Gamepad.SwapAB = "true", "true"
		swapped := NewKeyboardState(LayoutQWERTY)
		padMarks(swapped, cfg, ControllerProfiles[ProfileXbox], bothSticks, false)
		if !reflect.DeepEqual(plain.Badges, swapped.Badges) || !reflect.DeepEqual(plain.Glyphs, swapped.Glyphs) ||
			!reflect.DeepEqual(plain.PopupHint, swapped.PopupHint) || !reflect.DeepEqual(plain.SuperHint, swapped.SuperHint) ||
			!reflect.DeepEqual(plain.Legend, swapped.Legend) {
			t.Errorf("%s: swap_xy and swap_ab changed the marks", hints)
		}
	}
}
