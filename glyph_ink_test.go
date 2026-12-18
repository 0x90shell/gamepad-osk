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

// Every brand icon keeps its color over the theme's ring color, in every theme and on every key
// state: none falls back to the glyph color. Icons without a brand color take ink, no ring.
func TestPadIconColors(t *testing.T) {
	for name, th := range Themes {
		ink, ring := steadyGlyph(th), padRing(th)
		if fill, under := padIconColors(KeyBadge{Icon: "x"}, ink, ring); fill != ink || under.A != 0 {
			t.Errorf("%s: plain icon %v ring %v, want %v and no ring", name, fill, under, ink)
		}
		for _, p := range ControllerProfiles {
			for _, col := range p.Colors {
				fill, under := padIconColors(KeyBadge{Icon: "x", Color: col}, ink, ring)
				if fill != col || under != ring {
					t.Errorf("%s: brand %v drawn %v ring %v, want ring %v", name, col, fill, under, ring)
				}
			}
		}
	}
}

// Each theme rings its brand icons in black or white, whichever reads better on its keys: one
// color for all of them, and at least 4.5:1 there
func TestPadRing(t *testing.T) {
	black, white := c(0, 0, 0), c(255, 255, 255)
	counts := map[Color]int{}
	for name, th := range Themes {
		got := padRing(th)
		want := white
		if contrastRatio(black, th.KeyBg) > contrastRatio(white, th.KeyBg) {
			want = black
		}
		if got != want {
			t.Errorf("%s: ring %v, want %v on keys %v", name, got, want, th.KeyBg)
		}
		if r := contrastRatio(got, th.KeyBg); r < 4.5 {
			t.Errorf("%s: ring %v is %.2f:1 on the keys, want 4.5", name, got, r)
		}
		// the letter shows the ring color on the brand color: white on Xbox yellow is the
		// weakest, 2.06:1, kept as is
		for _, p := range ControllerProfiles {
			for button, col := range p.Colors {
				if r := contrastRatio(got, col); r < 2 {
					t.Errorf("%s: %s %s letter %v is %.2f:1 on %v, want 2", name, p.ID, button, got, r, col)
				}
			}
		}
		counts[got]++
	}
	if counts[black] == 0 || counts[white] == 0 {
		t.Errorf("rings %v: want both black and white in use", counts)
	}
}

// The disc under a brand icon is a circle centered on the icon's ink, 1 px wider on each side and
// an even number of pixels across
func TestPadDisc(t *testing.T) {
	dst := FRect{X: 10, Y: 20, W: 40, H: 40}
	for _, tc := range []struct {
		ink  GlyphInk
		s    float32
		asc  float32
		want FRect
	}{
		{GlyphInk{MinX: 2, MaxX: 32, MinY: -4, MaxY: 26}, 1, 30, FRect{X: 11, Y: 23, W: 32, H: 32}},
		{GlyphInk{MinX: 0, MaxX: 21, MinY: 0, MaxY: 21}, 1, 21, FRect{X: 8.5, Y: 18.5, W: 24, H: 24}},
		{GlyphInk{MinX: 2, MaxX: 32, MinY: -4, MaxY: 26}, 0.5, 30, FRect{X: 9.5, Y: 20.5, W: 18, H: 18}},
	} {
		got := padDisc(dst, tc.asc, tc.ink, tc.s)
		if got != tc.want {
			t.Errorf("ink %+v scale %v: disc %+v, want %+v", tc.ink, tc.s, got, tc.want)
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

// The disc sits under the icon's scaled ink: an icon shrunk to maxH gets a disc its new size
func TestIconRects(t *testing.T) {
	ink := GlyphInk{MinX: 2, MaxX: 32, MinY: -4, MaxY: 26}
	rect := FRect{X: 100, Y: 50, W: 60, H: 60}
	for _, maxH := range []float32{0, 15} {
		for _, align := range []TextAlign{AlignCenter, AlignBottomRight} {
			dst, disc := iconRects(rect, 40, 40, 30, ink, align, maxH)
			s := inkScale(ink.MaxY-ink.MinY, maxH)
			if want := padDisc(dst, 30, ink, s); disc != want {
				t.Errorf("maxH %v align %v: disc %+v, want %+v", maxH, align, disc, want)
			}
			if lo, hi := (ink.MaxY-ink.MinY)*s+1, (ink.MaxY-ink.MinY)*s+3; disc.W < lo || disc.W > hi {
				t.Errorf("maxH %v align %v: disc %v across, want %v to %v", maxH, align, disc.W, lo, hi)
			}
		}
	}
}

// A Pad Test face letter is drawn as a key's icon is: its brand color ringed in the theme's black
// or white, or no brand color and no ring; held, in the cursor's label color with no ring
func TestTestFaceInk(t *testing.T) {
	r := &Renderer{}
	for name, th := range Themes {
		r.theme = th
		r.setTextColors()
		brand := c(232, 170, 0)
		if fill, ring := r.testFaceInk(brand, false, th.KeyBg); fill != brand || ring != padRing(th) {
			t.Errorf("%s: letter %v ring %v, want %v ring %v", name, fill, ring, brand, padRing(th))
		}
		if fill, ring := r.testFaceInk(Color{}, false, th.KeyBg); fill != r.glyphInk || ring.A != 0 {
			t.Errorf("%s: plain letter %v ring %v, want %v and no ring", name, fill, ring, r.glyphInk)
		}
		want := readableText(r.cursorText, th.HighlightBg)
		if fill, ring := r.testFaceInk(brand, true, th.HighlightBg); fill != want || ring.A != 0 {
			t.Errorf("%s: held letter %v ring %v, want %v and no ring", name, fill, ring, want)
		}
	}
}

// The renderer's glyph color and pad ring color are the theme's after every theme change
func TestGlyphInkFollowsTheme(t *testing.T) {
	r := &Renderer{}
	for name, th := range Themes {
		r.theme = th
		r.setTextColors()
		if want := steadyGlyph(th); r.glyphInk != want {
			t.Errorf("%s: glyph ink %v, want %v", name, r.glyphInk, want)
		}
		if want := padRing(th); r.padRing != want {
			t.Errorf("%s: pad ring %v, want %v", name, r.padRing, want)
		}
	}
}
