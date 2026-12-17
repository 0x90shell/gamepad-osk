package main

import "testing"

// plainFills are the fills an unlit pad glyph sits on: key, modifier, F-key, and the background
// under the status bar hint and the legend
func plainFills(th Theme) []Color { return []Color{th.KeyBg, th.ModifierBg, th.FnKeyBg, th.Bg} }

// stepToward is the test's own 1% mix of the glyph color toward the label color
func stepToward(th Theme, i int) Color {
	g, k, f := th.GlyphColor, th.KeyText, float64(i)/100
	mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*f + 0.5) }
	return Color{R: mix(g.R, k.R), G: mix(g.G, k.G), B: mix(g.B, k.B), A: 255}
}

// Every theme's pad glyph color reads 3:1 on every plain fill, and a glyph color that already does
// is kept as the theme set it
func TestSteadyGlyphReadable(t *testing.T) {
	for name, th := range Themes {
		got := steadyGlyph(th)
		passes := true
		for _, f := range plainFills(th) {
			if contrastRatio(got, f) < 3 {
				t.Errorf("%s: glyph %v is %.2f:1 on %v, want 3", name, got, contrastRatio(got, f), f)
			}
			passes = passes && contrastRatio(th.GlyphColor, f) >= 3
		}
		if passes && got != th.GlyphColor {
			t.Errorf("%s: glyph color %v already reads, changed to %v", name, th.GlyphColor, got)
		}
	}
}

// The nudge stops at the first 1% step toward the label color that reads 3:1 on every plain fill:
// the step before it does not, or the label color is used because no step does
func TestSteadyGlyphNoFurther(t *testing.T) {
	reads := func(th Theme, c Color) bool {
		for _, f := range plainFills(th) {
			if contrastRatio(c, f) < 3 {
				return false
			}
		}
		return true
	}
	for name, th := range Themes {
		got, at := steadyGlyph(th), -1
		for i := range 101 {
			if stepToward(th, i) == got {
				at = i
				break
			}
		}
		switch {
		case at < 0 && got == th.KeyText:
			for i := range 101 {
				if reads(th, stepToward(th, i)) {
					t.Errorf("%s: glyph took the label color, but step %d%% already reads", name, i)
					break
				}
			}
		case at < 0:
			t.Errorf("%s: glyph %v is not a step from %v toward %v", name, got, th.GlyphColor, th.KeyText)
		case at > 0 && reads(th, stepToward(th, at-1)):
			t.Errorf("%s: glyph at step %d%%, but step %d%% already reads", name, at, at-1)
		}
	}
}

// Lit keys (cursor, blink, armed) draw glyphs in their label color, plain keys in the steady one
func TestKeyGlyphInk(t *testing.T) {
	steady, label := c(1, 2, 3), c(4, 5, 6)
	if got := keyGlyphInk(steady, label, false); got != steady {
		t.Errorf("plain key: %v, want the steady glyph color", got)
	}
	if got := keyGlyphInk(steady, label, true); got != label {
		t.Errorf("lit key: %v, want the label color", got)
	}
}

// Every brand icon keeps its color and gets a ring in the label color, in every theme and on every
// key state: none falls back to the glyph color. Icons without a brand color take ink, no ring.
func TestPadIconColors(t *testing.T) {
	for name, th := range Themes {
		cur := readableText(c(255, 255, 255), th.HighlightBg)
		blink := flashColor(th)
		labels := []Color{th.KeyText, th.ModifierActiveText, cur, readableText(cur, blink)}
		ink := steadyGlyph(th)
		for _, label := range labels {
			if fill, ring := padIconColors(KeyBadge{Icon: "x"}, ink, label); fill != ink || ring.A != 0 {
				t.Errorf("%s: plain icon %v ring %v, want %v and no ring", name, fill, ring, ink)
			}
			for _, p := range ControllerProfiles {
				for _, col := range p.Colors {
					fill, ring := padIconColors(KeyBadge{Icon: "x", Color: col}, ink, label)
					if fill != col || ring != label {
						t.Errorf("%s: brand %v drawn %v ring %v, want ring %v", name, col, fill, ring, label)
					}
				}
			}
		}
	}
}

// The ring a brand icon gets reads against its key: the label colors are held to 3:1 on their fills
func TestPadIconRingReadable(t *testing.T) {
	for name, th := range Themes {
		cur := readableText(c(255, 255, 255), th.HighlightBg)
		blink := flashColor(th)
		pairs := [][2]Color{{th.KeyText, th.KeyBg}, {th.KeyText, th.ModifierBg}, {th.KeyText, th.FnKeyBg},
			{cur, th.HighlightBg}, {readableText(cur, blink), blink}, {th.ModifierActiveText, th.ModifierActiveBg},
			{th.KeyText, th.Bg}}
		for _, p := range pairs {
			if got := contrastRatio(p[0], p[1]); got < 3 {
				t.Errorf("%s: ring %v on %v is %.2f:1, want 3", name, p[0], p[1], got)
			}
		}
	}
}

// A key's glyph takes the label color exactly when keyColors draws the key in a state color:
// cursor, blink, or an armed modifier
func TestLitKey(t *testing.T) {
	th := Themes["sand"]
	kb := NewKeyboardState(LayoutQWERTY)
	cursorText := readableText(c(255, 255, 255), th.HighlightBg)
	var keys []KeyDef
	for _, label := range []string{"Super", "Space", "Shift", "Caps", "Ctrl", "Alt"} {
		cursorOn(t, kb, label)
		keys = append(keys, kb.CurrentKey())
	}
	plain := map[Color]bool{th.KeyBg: true, th.ModifierBg: true, th.FnKeyBg: true}
	// one modifier armed at a time, so a litKey that reads the wrong flag fails
	arms := []struct {
		name string
		flag *bool
	}{{"none", nil}, {"shift", &kb.ShiftActive}, {"caps", &kb.CapsActive}, {"ctrl", &kb.CtrlActive},
		{"alt", &kb.AltActive}, {"meta", &kb.MetaActive}}
	for _, key := range keys {
		for _, arm := range arms {
			if arm.flag != nil {
				*arm.flag = true
			}
			for _, cur := range []bool{false, true} {
				for _, flash := range []bool{false, true} {
					bg, _, _ := keyColors(th, cursorText, key, kb, cur, flash)
					if got, want := litKey(key, kb, cur, flash), !plain[bg]; got != want {
						t.Errorf("%s armed=%s cursor=%v blink=%v: lit %v, want %v (fill %v)", key.Label, arm.name, cur, flash, got, want, bg)
					}
				}
			}
			if arm.flag != nil {
				*arm.flag = false
			}
		}
	}
}

// The ring is the mark drawn at all eight neighboring pixels
func TestRingOffsets(t *testing.T) {
	seen := map[[2]float32]bool{}
	for _, d := range ringOffsets {
		if d == ([2]float32{}) || d[0] < -1 || d[0] > 1 || d[1] < -1 || d[1] > 1 || seen[d] {
			t.Errorf("ring offset %v: want each of the eight neighbors once", d)
		}
		seen[d] = true
	}
}

// The Pad Test page colors its face button letters as the keys do: brand colors only with pad_color
func TestTestFaceColor(t *testing.T) {
	p := ControllerProfiles[ProfileXbox]
	for _, hints := range []string{"pad", "generic", "text", "off", ""} {
		if got := testFaceColor(p, "a", hints); got.A != 0 {
			t.Errorf("key_hints %q: letter in %v, want no brand color", hints, got)
		}
	}
	if got := testFaceColor(p, "a", "pad_color"); got != p.Colors["a"] {
		t.Errorf("pad_color: letter in %v, want %v", got, p.Colors["a"])
	}
}

// The renderer's glyph color is the theme's steady one after every theme change
func TestGlyphInkFollowsTheme(t *testing.T) {
	r := &Renderer{}
	for name, th := range Themes {
		r.theme = th
		r.setTextColors()
		if want := steadyGlyph(th); r.glyphInk != want {
			t.Errorf("%s: glyph ink %v, want %v", name, r.glyphInk, want)
		}
	}
}
