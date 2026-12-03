package main

import (
	"math"
	"testing"
)

func TestShadowColorFromTheme(t *testing.T) {
	light := Themes["light"]
	if got := shadowColor(light); got != light.KeyShadow {
		t.Errorf("shadowColor(light) = %v, want theme value %v", got, light.KeyShadow)
	}
}

func TestShadowColorDerived(t *testing.T) {
	for name, theme := range Themes {
		if theme.KeyShadow != (Color{}) {
			continue
		}
		bg := theme.Bg
		got := shadowColor(theme)
		want := Color{R: bg.R / 2, G: bg.G / 2, B: bg.B / 2, A: 255}
		if got != want {
			t.Errorf("theme %q: derived shadow %v, want 50%% of bg %v = %v", name, got, bg, want)
		}
		if got.A != 255 {
			t.Errorf("theme %q: derived shadow alpha = %d, want 255", name, got.A)
		}
		if got.R > bg.R || got.G > bg.G || got.B > bg.B {
			t.Errorf("theme %q: derived shadow %v is not darker than bg %v", name, got, bg)
		}
		bgBlack := bg.R == 0 && bg.G == 0 && bg.B == 0
		black := got.R == 0 && got.G == 0 && got.B == 0
		if !bgBlack && (black || got == Color{R: bg.R, G: bg.G, B: bg.B, A: 255}) {
			t.Errorf("theme %q: derived shadow %v not visibly darker than bg %v", name, got, bg)
		}
	}
}

func TestShadowOffset(t *testing.T) {
	tests := []struct {
		unit, pad, want int32
	}{
		{40, 4, 1},   // small key: at least 1 px
		{80, 4, 2},   // unit/40
		{200, 4, 3},  // capped at pad-1
		{200, 10, 5}, // unit/40 below the cap
		{80, 1, 0},   // gap too small: no shadow
		{80, 0, 0},
	}
	for _, tt := range tests {
		if got := shadowOffset(tt.unit, tt.pad); got != tt.want {
			t.Errorf("shadowOffset(%d, %d) = %d, want %d", tt.unit, tt.pad, got, tt.want)
		}
	}
}

func TestGlowThemesSetShadow(t *testing.T) {
	// A shadow derived from a black or near-black background is invisible,
	// so these themes set their own glow color.
	glow := []string{
		"neon", "cga", "zx_spectrum", "high_contrast", // border color
		"matrix", "retro", "terminal", "virtualboy", // 60% of label color
		"cyberpunk", "midnight", "sunset", // 60% of label color
		"ember", "synthwave", // 60% of accent color, raised to 2.75:1
		// Dark themes whose derived shadow barely shows
		"ayu_dark", "wine", "gotham", "navy", "teal", "copper", // accent, raised to 2.75:1
		"oxocarbon", "olive", "forest", "coral", // 60% of label color
		"gold", "nightfox", "vapor", "ice", // 60% of label color
	}
	for _, name := range glow {
		if Themes[name].KeyShadow == (Color{}) {
			t.Errorf("theme %q: KeyShadow not set", name)
		}
	}
	// Any pure black background needs one too.
	for name, theme := range Themes {
		if max(theme.Bg.R, theme.Bg.G, theme.Bg.B) <= 5 && theme.KeyShadow == (Color{}) {
			t.Errorf("theme %q has a black background but no KeyShadow", name)
		}
	}
}

func TestContrastRatio(t *testing.T) {
	black, white := c(0, 0, 0), c(255, 255, 255)
	if got := contrastRatio(black, white); got < 20.99 || got > 21.01 {
		t.Errorf("black on white = %.3f, want 21", got)
	}
	if got := contrastRatio(white, black); got < 20.99 || got > 21.01 {
		t.Errorf("white on black = %.3f, want 21 (order must not matter)", got)
	}
	if got := contrastRatio(white, white); got != 1 {
		t.Errorf("white on white = %.3f, want 1", got)
	}
}

func TestReadableText(t *testing.T) {
	black, white := c(0, 0, 0), c(255, 255, 255)
	if got := readableText(white, c(38, 139, 210)); got != white {
		t.Errorf("white on dark blue = %v, want white kept", got)
	}
	if got := readableText(white, c(255, 255, 0)); got != black {
		t.Errorf("white on yellow = %v, want black", got)
	}
	if got := readableText(c(60, 60, 60), c(20, 20, 20)); got != white {
		t.Errorf("dark grey on near-black = %v, want white", got)
	}
}

func TestHighlightTextReadable(t *testing.T) {
	// Every theme's cursor label and selected accent must reach 3:1, keep
	// white where white passes, and match each other.
	for name, theme := range Themes {
		r := &Renderer{theme: theme}
		r.setTextColors()
		if got := contrastRatio(r.cursorText, theme.HighlightBg); got < minTextContrast {
			t.Errorf("theme %q: cursor text %.2f:1", name, got)
		}
		if got := contrastRatio(r.accentSelText, theme.AccentHighlightBg); got < minTextContrast {
			t.Errorf("theme %q: selected accent text %.2f:1", name, got)
		}
		white := c(255, 255, 255)
		if contrastRatio(white, theme.HighlightBg) >= minTextContrast && r.cursorText != white {
			t.Errorf("theme %q: cursor text changed from white though white passes", name)
		}
		if contrastRatio(white, theme.AccentHighlightBg) >= minTextContrast && r.accentSelText != white {
			t.Errorf("theme %q: selected accent text changed from white though white passes", name)
		}
		// The selected accent sits right above the cursor key, so their
		// text must match when their backgrounds do.
		if theme.HighlightBg == theme.AccentHighlightBg && r.cursorText != r.accentSelText {
			t.Errorf("theme %q: cursor text %v differs from selected accent text %v", name, r.cursorText, r.accentSelText)
		}
	}
}

func TestPopupBorderPicksStrongerHighlight(t *testing.T) {
	// The popup border is whichever highlight color contrasts more with the
	// popup background, which is the gap color.
	for name, theme := range Themes {
		r := &Renderer{theme: theme}
		r.setTextColors()
		got := contrastRatio(r.popupBorder, theme.Bg)
		for _, alt := range []Color{theme.HighlightBg, theme.HighlightBorder} {
			if contrastRatio(alt, theme.Bg) > got {
				t.Errorf("theme %q: popup border %v, but %v contrasts more", name, r.popupBorder, alt)
			}
		}
	}
}

func TestFallbackText(t *testing.T) {
	ascii := func(c rune) bool { return c < 0x80 }
	all := func(rune) bool { return true }
	tests := []struct {
		s    string
		has  func(rune) bool
		want string
	}{
		{"\u25c0\u25b6", all, "\u25c0\u25b6"},
		{"\u25c0\u25b6", ascii, "< >"},
		{"\u27F9", ascii, "M+"},
		{"\u27FE", ascii, "M-"},
		{"\u2699", ascii, ""},
		{"Bksp", ascii, "Bksp"},
		{"\u00e9", ascii, "\u00e9"}, // no fallback known: unchanged
	}
	for _, tt := range tests {
		if got := fallbackText(tt.s, tt.has); got != tt.want {
			t.Errorf("fallbackText(%q) = %q, want %q", tt.s, got, tt.want)
		}
	}
}

// An armed modifier away from the cursor must look like neither the cursor nor
// an unarmed modifier, and its label must stay readable.
func TestArmedApartFromCursor(t *testing.T) {
	dist := func(a, b Color) float64 {
		dr, dg, db := float64(a.R)-float64(b.R), float64(a.G)-float64(b.G), float64(a.B)-float64(b.B)
		return math.Sqrt(dr*dr + dg*dg + db*db)
	}
	for name, theme := range Themes {
		a := theme.ModifierActiveBg
		if d := dist(a, theme.HighlightBg); d < 45 {
			t.Errorf("theme %q: armed fill %v is %.0f from the cursor fill %v, want 45 or more", name, a, d, theme.HighlightBg)
		}
		if d := dist(a, theme.ModifierBg); d < 45 {
			t.Errorf("theme %q: armed fill %v is %.0f from the unarmed fill %v, want 45 or more", name, a, d, theme.ModifierBg)
		}
		if cr := contrastRatio(theme.ModifierActiveText, a); cr < minTextContrast {
			t.Errorf("theme %q: armed label %v on %v is %.1f:1, want %.0f:1", name, theme.ModifierActiveText, a, cr, minTextContrast)
		}
	}
}

func TestFlashColor(t *testing.T) {
	dark := Themes["dark"]
	if dark.FlashBg != (Color{}) {
		t.Fatal("dark sets FlashBg; the derived case needs a theme without it")
	}
	h := dark.HighlightBg // c(60, 110, 180): 45% of the way to white
	if got, want := flashColor(dark), c(148, 175, 214); got != want {
		t.Errorf("dark: derived blink %v from cursor %v, want %v", got, h, want)
	}
	if got, want := flashColor(Themes["monokai"]), c(91, 124, 25); got != want {
		t.Errorf("monokai: blink %v, want its FlashBg %v", got, want)
	}
}

// A modifier sent alone must visibly blink: its color is far from the cursor
// it is under, and its label stays readable.
func TestFlashApartFromCursor(t *testing.T) {
	for name, theme := range Themes {
		f, h := flashColor(theme), theme.HighlightBg
		dr, dg, db := float64(f.R)-float64(h.R), float64(f.G)-float64(h.G), float64(f.B)-float64(h.B)
		if d := math.Sqrt(dr*dr + dg*dg + db*db); d < 45 {
			t.Errorf("theme %q: blink %v is %.0f from the cursor fill %v, want 45 or more", name, f, d, h)
		}
		label := readableText(readableText(c(255, 255, 255), h), f)
		if cr := contrastRatio(label, f); cr < minTextContrast {
			t.Errorf("theme %q: blink label %v on %v is %.1f:1, want %.0f:1", name, label, f, cr, minTextContrast)
		}
	}
}

// keyColors: Super blinking (also while armed, as when a hold follows a tap),
// under the cursor armed, armed away from the cursor, plain; a blinking Space
// keeps the cursor look; a borderless theme outlines the blink in its fill.
func TestKeyColors(t *testing.T) {
	th := Themes["sand"]
	kb := NewKeyboardState(LayoutQWERTY)
	cursorOn(t, kb, "Super")
	super := kb.CurrentKey()
	cursorOn(t, kb, "Space")
	space := kb.CurrentKey()
	cursorText := readableText(c(255, 255, 255), th.HighlightBg)
	flashText := readableText(cursorText, flashColor(th))
	for _, tc := range []struct {
		name              string
		key               KeyDef
		armed, cur, flash bool
		bg, border, text  Color
	}{
		{"Super blinking", super, false, true, true, flashColor(th), th.HighlightBorder, flashText},
		{"Super blinking while armed", super, true, true, true, flashColor(th), th.HighlightBorder, flashText},
		{"Super armed under the cursor", super, true, true, false, th.HighlightBg, th.HighlightBorder, cursorText},
		{"Super armed away from the cursor", super, true, false, false, th.ModifierActiveBg, th.HighlightBorder, th.ModifierActiveText},
		{"Super plain", super, false, false, false, th.ModifierBg, th.KeyBorder, th.KeyText},
		{"Space blinking", space, false, false, true, th.HighlightBg, th.HighlightBorder, cursorText},
	} {
		kb.MetaActive = tc.armed
		bg, border, text := keyColors(th, cursorText, tc.key, kb, tc.cur, tc.flash)
		if bg != tc.bg || border != tc.border || text != tc.text {
			t.Errorf("%s: fill %v border %v label %v, want %v %v %v", tc.name, bg, border, text, tc.bg, tc.border, tc.text)
		}
	}
	light := Themes["light"]
	if !light.Borderless {
		t.Fatal("light is not borderless; the borderless check needs a theme that is")
	}
	kb.MetaActive = false
	if bg, border, _ := keyColors(light, cursorText, super, kb, true, true); border != bg {
		t.Errorf("light, Super blinking: border %v, want the fill %v (borderless)", border, bg)
	}
}

// Every row ends at the same x, with one gap between keys, at sizes whose
// pitch splits unevenly (0.75 and 1.25 keys).
func TestKeySpanRowsEndTogether(t *testing.T) {
	for _, size := range []struct{ unit, pad int32 }{{60, 4}, {38, 4}, {41, 3}, {30, 0}} {
		var end int32
		for ri, row := range LayoutQWERTY {
			x, _ := keySpan(row, 0, size.unit, size.pad)
			if x != size.pad {
				t.Errorf("unit %d row %d: first key at %d, want %d", size.unit, ri, x, size.pad)
			}
			for i := range row {
				x, w := keySpan(row, i, size.unit, size.pad)
				switch {
				case i+1 < len(row):
					if nx, _ := keySpan(row, i+1, size.unit, size.pad); nx-(x+w) != size.pad {
						t.Errorf("unit %d row %d: gap after key %d is %d, want %d", size.unit, ri, i, nx-(x+w), size.pad)
					}
				case ri == 0:
					end = x + w
				case x+w != end:
					t.Errorf("unit %d row %d ends at %d, row 0 at %d", size.unit, ri, x+w, end)
				}
			}
		}
		if w, _ := CalcWindowSize(LayoutQWERTY, size.unit, size.pad, 20); w != end+size.pad {
			t.Errorf("unit %d: window %d wide, rows end at %d", size.unit, w, end)
		}
	}
}

// A key w units wide covers the w-1 gaps inside it.
func TestKeySpanWidths(t *testing.T) {
	row := []KeyDef{{Width: 1}, {Width: 2}, {Width: 1.5}}
	for i, want := range []struct{ x, w int32 }{{4, 60}, {68, 124}, {196, 92}} {
		if x, w := keySpan(row, i, 60, 4); x != want.x || w != want.w {
			t.Errorf("key %d: x %d w %d, want x %d w %d", i, x, w, want.x, want.w)
		}
	}
	// Pitch 42: 0.75 keys land on half pixels. Edges round half up, so the
	// first key is a pixel wider than the second.
	row = []KeyDef{{Width: 0.75}, {Width: 0.75}, {Width: 1}}
	for i, want := range []struct{ x, w int32 }{{4, 28}, {36, 27}, {67, 38}} {
		if x, w := keySpan(row, i, 38, 4); x != want.x || w != want.w {
			t.Errorf("pitch 42 key %d: x %d w %d, want x %d w %d", i, x, w, want.x, want.w)
		}
	}
}

// An empty row does not count towards the window width.
func TestCalcWindowSizeEmptyRow(t *testing.T) {
	layout := [][]KeyDef{{}, {{Width: 1}, {Width: 2}}}
	if w, _ := CalcWindowSize(layout, 60, 4, 20); w != 4+3*64-4+4 {
		t.Errorf("window %d wide, want %d", w, 4+3*64-4+4)
	}
}
