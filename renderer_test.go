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
	// Black or near-black backgrounds hide a derived shadow, so these themes set their own
	glow := []string{
		"neon", "cga", "zx_spectrum", "high_contrast", // border color
		"matrix", "retro", "terminal", "virtualboy", // 60% of label color
		"cyberpunk", "midnight", "sunset", // 60% of label color
		"ember", "synthwave", // 60% of accent color, raised to 2.75:1
		"ayu_dark", "wine", "gotham", "navy", "teal", "copper", // accent, raised to 2.75:1
		"oxocarbon", "olive", "forest", "coral", // 60% of label color
		"gold", "nightfox", "vapor", "ice", // 60% of label color
	}
	for _, name := range glow {
		if Themes[name].KeyShadow == (Color{}) {
			t.Errorf("theme %q: KeyShadow not set", name)
		}
	}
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
		t.Errorf("dark gray on near-black = %v, want white", got)
	}
}

func TestHighlightTextReadable(t *testing.T) {
	// Cursor label and selected accent reach 3:1 and match each other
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
		// The accent sits above the cursor key, so text matches when backgrounds do
		if theme.HighlightBg == theme.AccentHighlightBg && r.cursorText != r.accentSelText {
			t.Errorf("theme %q: cursor text %v differs from selected accent text %v", name, r.cursorText, r.accentSelText)
		}
	}
}

func TestPopupBorderPicksStrongerHighlight(t *testing.T) {
	// The popup border is the more contrasting highlight against the gap color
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
		{textDpad, ascii, "D-pad"},
		{"Bksp", ascii, "Bksp"},
		{"\u00e9", ascii, "\u00e9"}, // no fallback known: unchanged
	}
	for _, tt := range tests {
		if got := fallbackText(tt.s, tt.has); got != tt.want {
			t.Errorf("fallbackText(%q) = %q, want %q", tt.s, got, tt.want)
		}
	}
}

// An armed modifier away from the cursor looks unlike the cursor and an unarmed modifier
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

// A modifier sent alone blinks far from the cursor color with a readable label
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

// keyColors for blink, armed and plain keys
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

// Rows end at the same x at sizes where the pitch splits unevenly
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

func TestKeySpanWidths(t *testing.T) {
	row := []KeyDef{{Width: 1}, {Width: 2}, {Width: 1.5}}
	for i, want := range []struct{ x, w int32 }{{4, 60}, {68, 124}, {196, 92}} {
		if x, w := keySpan(row, i, 60, 4); x != want.x || w != want.w {
			t.Errorf("key %d: x %d w %d, want x %d w %d", i, x, w, want.x, want.w)
		}
	}
	// Pitch 42: 0.75 keys land on half pixels and round up
	row = []KeyDef{{Width: 0.75}, {Width: 0.75}, {Width: 1}}
	for i, want := range []struct{ x, w int32 }{{4, 28}, {36, 27}, {67, 38}} {
		if x, w := keySpan(row, i, 38, 4); x != want.x || w != want.w {
			t.Errorf("pitch 42 key %d: x %d w %d, want x %d w %d", i, x, w, want.x, want.w)
		}
	}
}

func TestCalcWindowSizeEmptyRow(t *testing.T) {
	layout := [][]KeyDef{{}, {{Width: 1}, {Width: 2}}}
	if w, _ := CalcWindowSize(layout, 60, 4, 20); w != 4+3*64-4+4 {
		t.Errorf("window %d wide, want %d", w, 4+3*64-4+4)
	}
}

// The window fills scale of the screen within a pixel per unit, whatever the padding
func TestUnitSizeFollowsScale(t *testing.T) {
	const units = 15 // QWERTY's widest row
	for _, sw := range []int32{1280, 1920, 2560, 3840} {
		for _, scale := range []int{50, 70, 100} {
			for _, pad := range []int{0, 4, 12, 40} {
				cfg := DefaultConfig()
				cfg.Keys.Scale, cfg.Keys.Padding = scale, pad
				unit := CalcUnitSize(LayoutQWERTY, sw, cfg)
				if unit == minUnitSize {
					continue // the smallest keys: the window grows past scale
				}
				w, _ := CalcWindowSize(LayoutQWERTY, unit, int32(pad), 20) //nolint:gosec // G115: small test padding
				target := sw * int32(scale) / 100                          //nolint:gosec // G115: small test scale
				if w > target || w <= target-units {
					t.Errorf("%d px at %d%%, padding %d: window %d wide, want %d or up to %d less", sw, scale, pad, w, target, units-1)
				}
			}
		}
	}
}

// unit_size beats scale, scale 0 means 70%, keys stay at 40 px or more,
// auto or fixed
func TestUnitSizeLimits(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Keys.UnitSize = 45
	if u := CalcUnitSize(LayoutQWERTY, 1920, cfg); u != 45 {
		t.Errorf("unit_size 45: unit %d", u)
	}
	cfg.Keys.UnitSize, cfg.Keys.Scale, cfg.Keys.Padding = 0, 0, 4
	want := CalcUnitSize(LayoutQWERTY, 1920, func() Config { c := cfg; c.Keys.Scale = 70; return c }())
	if u := CalcUnitSize(LayoutQWERTY, 1920, cfg); u != want {
		t.Errorf("scale 0: unit %d, want %d as at 70%%", u, want)
	}
	cfg.Keys.Scale = 50
	if u := CalcUnitSize(LayoutQWERTY, 640, cfg); u != 40 {
		t.Errorf("640 px at 50%%: unit %d, want 40", u)
	}
	if u := CalcUnitSize(LayoutQWERTY, 1280, cfg); u != 40 {
		t.Errorf("1280 px at 50%%: unit %d, want 40 (38 would be under the floor)", u)
	}
	cfg.Keys.UnitSize = 25
	if u := CalcUnitSize(LayoutQWERTY, 1920, cfg); u != 40 {
		t.Errorf("unit_size 25: unit %d, want 40", u)
	}
	cfg.Keys.UnitSize = 0
	if u := CalcUnitSize(LayoutQWERTY, 100000, cfg); u != 1000 {
		t.Errorf("100000 px at 50%%: unit %d, want 1000", u)
	}
	if u := CalcUnitSize(nil, 1920, cfg); u != 40 {
		t.Errorf("no keys: unit %d, want 40", u)
	}
	cfg.Keys.UnitSize = 1200 // a config the rules did not check, as the tests build them
	if u := CalcUnitSize(LayoutQWERTY, 1920, cfg); u != 1000 {
		t.Errorf("unit_size 1200: unit %d, want 1000", u)
	}
}

// Icons take the largest size from 150% to 125% that fits one line, else 150%
func TestIconPct(t *testing.T) {
	for _, c := range []struct {
		name       string
		fits, want int
	}{
		{"fits at the largest", 150, 150},
		{"steps down to fit", 135, 135},
		{"fits only at the smallest", 125, 125},
		{"never fits", 0, 150},
	} {
		var tried []int
		got := iconPct(func(pct int, squeeze bool) bool {
			if !squeeze {
				tried = append(tried, pct)
			}
			return pct <= c.fits
		})
		if got != c.want {
			t.Errorf("%s: %d%%, want %d%%", c.name, got, c.want)
		}
		for i, pct := range tried {
			if pct != iconPctMax-i*iconPctStep || pct < iconPctMin {
				t.Errorf("%s: tried %v, want 150 down by 5 to 125 at most", c.name, tried)
				break
			}
		}
	}
	// full gaps at a smaller size come before squeezed gaps at a larger one
	if got := iconPct(func(pct int, squeeze bool) bool { return squeeze || pct <= 130 }); got != 130 {
		t.Errorf("full gaps fit at 130%%, squeezed at 150%%: %d%%, want 130%%", got)
	}
	if got := iconPct(func(pct int, squeeze bool) bool { return squeeze && pct <= 140 }); got != 140 {
		t.Errorf("only squeezed gaps fit, at 140%%: %d%%, want 140%%", got)
	}
}

// An icon's ink, not its line box, sits bottom-right on keys and centered in the legend
func TestInkRect(t *testing.T) {
	rect := FRect{X: 10, Y: 20, W: 50, H: 40}
	// a texture 20x30, baseline 24 down; ink 1 to 17 across, 6 to 26 down
	ink := GlyphInk{MinX: 1, MaxX: 17, MinY: -2, MaxY: 18}
	if got, want := inkRect(rect, 20, 30, 24, ink, AlignBottomRight), (FRect{X: 43, Y: 34, W: 20, H: 30}); got != want {
		t.Errorf("bottom right: %+v, want %+v (ink corner on the rect's)", got, want)
	}
	if got, want := inkRect(rect, 20, 30, 24, ink, AlignCenter), (FRect{X: 26, Y: 24, W: 20, H: 30}); got != want {
		t.Errorf("center: %+v, want %+v (ink middle on the rect's)", got, want)
	}
	// left and right: the ink on that edge, centered up and down as AlignCenter is
	if got, want := inkRect(rect, 20, 30, 24, ink, AlignLeft), (FRect{X: 9, Y: 24, W: 20, H: 30}); got != want {
		t.Errorf("left: %+v, want %+v", got, want)
	}
	if got, want := inkRect(rect, 20, 30, 24, ink, AlignRight), (FRect{X: 43, Y: 24, W: 20, H: 30}); got != want {
		t.Errorf("right: %+v, want %+v", got, want)
	}
}

// A capped icon shrinks about its ink: the ink still lands where inkRect puts it
func TestIconRect(t *testing.T) {
	rect := FRect{X: 10, Y: 20, W: 50, H: 40}
	ink := GlyphInk{MinX: 1, MaxX: 17, MinY: -2, MaxY: 18} // 20 tall: a 10 px cap halves it
	if got, want := iconRect(rect, 20, 30, 24, ink, AlignBottomRight, 10), (FRect{X: 51.5, Y: 47, W: 10, H: 15}); got != want {
		t.Errorf("bottom right, capped: %+v, want %+v (ink corner on the rect's)", got, want)
	}
	if got, want := iconRect(rect, 20, 30, 24, ink, AlignCenter, 10), (FRect{X: 30.5, Y: 32, W: 10, H: 15}); got != want {
		t.Errorf("center, capped: %+v, want %+v", got, want)
	}
	for _, maxH := range []float32{0, 20, 30} {
		if got, want := iconRect(rect, 20, 30, 24, ink, AlignBottomRight, maxH), inkRect(rect, 20, 30, 24, ink, AlignBottomRight); got != want {
			t.Errorf("cap %v: %+v, want inkRect's %+v", maxH, got, want)
		}
	}
}

func TestShoulderIcons(t *testing.T) {
	table := padTable(DefaultConfig().Gamepad)
	for id, p := range ControllerProfiles {
		for _, b := range []string{"lb", "rb"} {
			if icon := buttonBadge(b, "pad", p, table).Icon; !shoulderIcons[icon] {
				t.Errorf("%s %s: icon %q not boosted", id, b, icon)
			}
		}
		for _, b := range []string{"a", "b", "x", "y", "lt", "rt", "select", "start", "l3", "r3"} {
			if icon := buttonBadge(b, "pad", p, table).Icon; shoulderIcons[icon] {
				t.Errorf("%s %s: icon %q boosted", id, b, icon)
			}
		}
	}
}

// Icons are one rune each, since ink placement and boost look at the whole string
func TestIconsOneRune(t *testing.T) {
	table := padTable(DefaultConfig().Gamepad)
	for id, p := range ControllerProfiles {
		for b := range table {
			if icon := buttonBadge(b, "pad", p, table).Icon; icon != "" && len([]rune(icon)) != 1 {
				t.Errorf("%s %s: icon %q is %d runes", id, b, icon, len([]rune(icon)))
			}
		}
	}
	for _, icon := range []string{iconLStick, iconRStick, iconDpad, dpadLeftRight} {
		if len([]rune(icon)) != 1 {
			t.Errorf("icon %q is not one rune", icon)
		}
	}
	for code, g := range BuildKeyGlyphs(DefaultConfig().Gamepad) {
		if len([]rune(g.Glyph)) != 1 {
			t.Errorf("key %d: glyph %q is not one rune", code, g.Glyph)
		}
	}
}

func openTestFonts(t *testing.T, unit int32) *fonts {
	t.Helper()
	if findFont("DejaVu Sans", "Liberation Sans", "FreeSans") == "" || findPromptFont() == "" {
		t.Skip("needs the label font and Promptfont")
	}
	f, err := openFonts(unit)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { f.closeFonts() })
	return &f
}

// With real fonts, icons shrink only as far as one legend line with full gaps needs; the gaps are
// squeezed only where no icon size leaves them full
func TestFitIcons(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Theme.Legend = true
	cfg.Gamepad.ToggleCombo = "select+start"
	unit := CalcUnitSize(LayoutQWERTY, 1920, cfg)
	f := openTestFonts(t, unit)
	const pad = 4
	width, _ := CalcWindowSize(LayoutQWERTY, unit, pad, 20)
	one := func(w int32, pct int, squeeze bool) bool {
		f.setLegendPct(pct)
		return legendOneLine(cfg, false, w-2*pad, f.legendMeasure(unit), squeeze)
	}
	keyIcons := f.iconFont(faceButtonGlyph)
	full, shrunk, squeezed, wrapped := false, false, false, false
	for w := width * 5 / 4; w > width/2; w -= 8 {
		f.fitIcons(cfg, false, w, unit, pad)
		pct := f.legendIcons.iconPct
		if lh := f.legendLineH(); lh < f.glyphSize*int32(pct)/100 { //nolint:gosec // a percent
			t.Errorf("%d px: line %d px, lower than the icons", w, lh)
		}
		if f.iconPct != iconPctMax || f.iconFont(faceButtonGlyph) != keyIcons {
			t.Fatalf("%d px: the legend's fit changed the keys' icons (%d%%)", w, f.iconPct)
		}
		squeeze := !one(w, iconPctMin, false)
		switch {
		case !one(w, iconPctMin, true):
			wrapped = true
			if pct != iconPctMax {
				t.Errorf("%d px: two lines at %d%%, want 150%%", w, pct)
			}
			continue
		case squeeze:
			squeezed = true
		case pct == iconPctMax:
			full = true
		default:
			shrunk = true
		}
		if !one(w, pct, squeeze) || pct < iconPctMax && one(w, pct+iconPctStep, squeeze) {
			t.Errorf("%d px, squeezed %v: %d%%, not the largest size on one line", w, squeeze, pct)
		}
	}
	if !full || !shrunk || !squeezed || !wrapped {
		t.Errorf("narrowing the window: full %v, shrunk %v, squeezed %v, wrapped %v; want each once", full, shrunk, squeezed, wrapped)
	}
}

// The popup's d-pad is one cross, about as wide as it is tall. The width is
// the drawn advance: two crosses side by side have one cross's ink each.
func TestDpadLeftRightSquare(t *testing.T) {
	f := openTestFonts(t, 60)
	g, ok := TTF3GlyphInk(f.iconFont(dpadLeftRight), []rune(dpadLeftRight)[0])
	if !ok {
		t.Fatalf("no ink for %q", dpadLeftRight)
	}
	w, _ := TTF3GetStringSize(f.iconFont(dpadLeftRight), dpadLeftRight)
	if r := float32(w) / (g.MaxY - g.MinY); r < 0.8 || r > 1.25 {
		t.Errorf("%q: %.2f times as wide as tall, want about 1", dpadLeftRight, r)
	}
}

// Start and Select go down until their button is level, inside the line; others stay
func TestWordDrop(t *testing.T) {
	for _, tc := range []struct {
		icon              string
		inkH, h, min, max float32
	}{{"⇸", 30, 48, 4, 6}, {"⇷", 30, 48, 4, 6}, {"⇸", 30, 34, 2, 2}, {"⇸", 30, 30, 0, 0}, {"⇸", 30, 20, 0, 0}, {"⇓", 30, 48, 0, 0}} {
		if d := wordDrop(tc.icon, tc.inkH, tc.h); d < tc.min || d > tc.max {
			t.Errorf("%s %v px in %v: down %v, want %v to %v", tc.icon, tc.inkH, tc.h, d, tc.min, tc.max)
		}
	}
}

// In a legend line L and R sit at the same height, and the button of Start and
// Select (the upper two thirds of their ink) is level with a face button
func TestPlaceIconLevel(t *testing.T) {
	leg := openTestFonts(t, 123).forLegend()
	rect := FRect{W: 60, H: 60}
	top := func(icon string) float32 {
		font := leg.iconFont(icon)
		w, h := TTF3GetStringSize(font, icon)
		dst, _, ok := placeIcon(font, icon, float32(w), float32(h), rect, AlignCenter, 0)
		ink, _ := TTF3GlyphInk(font, []rune("⇍")[0])
		if icon == "⇸" || icon == "⇷" {
			ink, _ = TTF3GlyphInk(font, []rune(icon)[0])
		}
		if !ok {
			t.Fatalf("%q was not placed", icon)
		}
		return dst.Y + float32(TTF3FontAscent(font)) - ink.MaxY
	}
	l, r := top(iconLStick), top(iconRStick)
	ring, _ := TTF3GlyphInk(leg.iconFont(iconLStick), []rune("⇍")[0])
	if mid := l + (ring.MaxY-ring.MinY)/2; l != r || mid < 29 || mid > 31 {
		t.Errorf("L at %v, R at %v, the middle at %v; want both centered at 30", l, r, mid)
	}
	for _, icon := range []string{"⇸", "⇷"} {
		ink, _ := TTF3GlyphInk(leg.iconFont(icon), []rune(icon)[0])
		if mid := top(icon) + (ink.MaxY-ink.MinY)*0.345; mid < 28.5 || mid > 31.5 {
			t.Errorf("%q: its button's middle is at %v, want 30", icon, mid)
		}
	}
}

// Shoulder icons draw as tall as face buttons at any size
func TestIconAndLegendSizes(t *testing.T) {
	f := openTestFonts(t, 60)
	ink := func(font *Font, icon string) float64 {
		g, ok := TTF3GlyphInk(font, []rune(icon)[0])
		if !ok {
			t.Fatalf("no ink for %q", icon)
		}
		return float64(g.MaxY - g.MinY)
	}
	face := ink(f.iconFont("⇓"), "⇓")
	for icon := range shoulderIcons {
		if icon == iconLStick || icon == iconRStick {
			continue // only in the legend
		}
		if r := ink(f.iconFont(icon), icon) / face; r < 0.8 || r > 1 {
			t.Errorf("%q: %.2f of a face button's height, want a little less", icon, r)
		}
	}
	leg := f.forLegend()
	if !shoulderIcons[iconLStick] || !shoulderIcons[iconRStick] {
		t.Error("the L and R sticks are not enlarged")
	}
	for icon := range shoulderIcons { // wide: smaller beside the words
		if icon == iconLStick || icon == iconRStick { // round: as tall as the stick clicks
			g, ok := iconInk(leg.iconFont(icon), []rune(icon)[0])
			h, l3 := float64(g.MaxY-g.MinY), ink(leg.iconFont("⇯"), "⇯")
			if w := float64(g.MaxX - g.MinX); !ok || math.Abs(h-l3) > 2 || math.Abs(w-h) > 2 {
				t.Errorf("legend %q: %.0fx%.0f px, want a circle of %.0f", icon, w, h, l3)
			}
			if w := leg.legendMeasure(60).chip(KeyBadge{Icon: icon}); float64(w) > h+4 {
				t.Errorf("legend %q takes %d px, want its ink (%.0f)", icon, w, h)
			}
			continue
		}
		if r := ink(leg.iconFont(icon), icon) / ink(leg.iconFont("⇓"), "⇓"); r < 0.65 || r > 0.78 {
			t.Errorf("legend %q: %.2f of a face button's height, want under four fifths", icon, r)
		}
	}
	for icon := range smallIcons {
		if r := ink(leg.iconFont(icon), icon) / ink(f.iconFont(icon), icon); r < 1.12 || r > 1.28 {
			t.Errorf("legend %q: %.2f of its size on the keys, want about 1.2", icon, r)
		}
		if h := ink(leg.iconFont(icon), icon); int32(h) > f.legendLineH() {
			t.Errorf("legend %q: %.0f px tall in a line of %d", icon, h, f.legendLineH())
		}
	}
	f65 := openTestFonts(t, 65)
	odd := f65.legendMeasure(65)
	if odd.textGap != 7 || odd.itemGap != 14 {
		t.Errorf("65 px keys: gaps %d and %d px, want 7 and 14 (a tenth of a key, rounded)", odd.textGap, odd.itemGap)
	}
	plus, _ := TTF3GetStringSize(f65.fontSmall, "+")
	slash, _ := TTF3GetStringSize(f65.fontSmall, "/")
	if sep := max(plus, slash); odd.chipGap != sep+2 {
		t.Errorf("65 px keys: %d px between buttons, want the + or / (%d) and 2", odd.chipGap, sep)
	}
	for _, c := range []struct{ unit, small, badge int32 }{{30, 10, 9}, {60, 15, 12}, {85, 21, 17}, {120, 30, 24}} {
		if s, b := smallFontPts(c.unit); s != c.small || b != c.badge {
			t.Errorf("unit %d: text %d pt, badges %d, want %d and %d", c.unit, s, b, c.small, c.badge)
		}
	}
	if got := f.legendMeasure(60).maxGap; got != 60 {
		t.Errorf("legend gaps grow to %d px, want a key (60)", got)
	}
	big := openTestFonts(t, 120)
	for _, c := range []struct {
		name       string
		small, big int32
	}{
		{"text", textH(f.fontSmall), textH(big.fontSmall)},
		{"badge", f.chipHeight(), big.chipHeight()},
		{"item gap", f.legendMeasure(60).itemGap, big.legendMeasure(120).itemGap},
		{"text gap", f.legendMeasure(60).textGap, big.legendMeasure(120).textGap},
	} {
		if r := float64(c.big) / float64(c.small); r < 1.85 || r > 2.15 {
			t.Errorf("%s: %d px at unit 60, %d at 120: want twice", c.name, c.small, c.big)
		}
	}
}

func textH(f *Font) int32 {
	_, h := TTF3GetStringSize(f, "Ag")
	return h
}

// With real fonts, every legend fits one line from 1280 to 3840 px, and the icons shrink before the
// gaps between the items do: 150 % without a show/hide combo, else a little less
func TestLegendOneLine(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Theme.Legend = true
	for i, sw := range []int32{1280, 1920, 2560, 3840, 1280, 1920, 2560, 3840} {
		cfg.Gamepad.ToggleCombo = map[bool]string{true: "select+start"}[i >= 4]
		unit := CalcUnitSize(LayoutQWERTY, sw, cfg)
		width, _ := CalcWindowSize(LayoutQWERTY, unit, 4, 20)
		f := openTestFonts(t, unit)
		for _, hints := range []string{"pad", "pad_color", "generic", "text"} {
			cfg.Theme.KeyHints = hints
			f.fitIcons(cfg, false, width, unit, 4)
			m := f.legendMeasure(unit)
			for id, p := range ControllerProfiles {
				lines, fm := layoutLegend(BuildLegend(cfg, hints, p, false, bothSticks), width-8, m)
				if len(lines) != 1 || cfg.Gamepad.ToggleCombo == "" && f.legendIcons.iconPct != iconPctMax {
					t.Errorf("%d px %s %s, combo %q: %d lines at %d%%", sw, hints, id, cfg.Gamepad.ToggleCombo, len(lines), f.legendIcons.iconPct)
				}
				if hints != "text" && fm.itemGap != m.itemGap {
					t.Errorf("%d px %s %s, combo %q: gaps squeezed to %d, want %d", sw, hints, id, cfg.Gamepad.ToggleCombo, fm.itemGap, m.itemGap)
				}
			}
		}
	}
}

// Small keys with the legend off need a third line, so it keeps two and drops Flip view first
func TestLegendCapRealFonts(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Theme.Legend = true
	cfg.Gamepad.ToggleCombo = "select+start"
	seen := map[string]bool{}
	for unit := int32(20); unit <= 65; unit++ {
		width, _ := CalcWindowSize(LayoutQWERTY, unit, 4, 20)
		f := openTestFonts(t, unit)
		for _, hints := range []string{"off", "pad", "pad_color", "generic", "text"} {
			cfg.Theme.KeyHints = hints
			f.fitIcons(cfg, false, width, unit, 4)
			m := f.legendMeasure(unit)
			if n, _ := f.legendSpace(cfg, false, width, unit, 4); n > legendMaxLines {
				t.Errorf("unit %d %s: %d lines kept", unit, hints, n)
			}
			for id, p := range ControllerProfiles {
				items := BuildLegend(cfg, hints, p, false, bothSticks)
				full := wrapLegend(items, width-8, fitMeasure(items, width-8, m))
				lines, _ := layoutLegend(items, width-8, m)
				drawn := map[string]bool{}
				for _, line := range lines {
					for _, it := range line {
						drawn[it.Text] = true
					}
				}
				switch {
				case len(full) <= legendMaxLines:
					if !drawn[textFlip] || !drawn[textOnOff] {
						t.Errorf("unit %d %s %s: fits %d lines but dropped items", unit, hints, id, len(full))
					}
				case drawn[textFlip]:
					t.Errorf("unit %d %s %s: %d lines needed, Flip view kept", unit, hints, id, len(full))
				case drawn[textOnOff]:
					seen["flip only"] = true
				default:
					seen["both"] = true
				}
			}
		}
	}
	t.Logf("drops seen: %v", seen)
	if !seen["flip only"] {
		t.Error("no size drops Flip view alone: the case does not show the order")
	}
}

// fitLegend starts from the largest icons: the settings preview reuses its
// fonts, and fitIcons leaves the last size alone when the legend is off
func TestFitLegendResetsIcons(t *testing.T) {
	f := openTestFonts(t, 60)
	f.setLegendPct(iconPctMin)
	cfg := DefaultConfig()
	cfg.Theme.Legend = false
	if rows, h := f.fitLegend(cfg, false, 1300, 60, 4); rows != 0 || h != 0 || f.legendIcons.iconPct != iconPctMax {
		t.Errorf("legend off: %d lines, %d px, icons %d%%; want none and %d%%", rows, h, f.legendIcons.iconPct, iconPctMax)
	}
}

// The face buttons are one circle: the clocks match any of them, and grow with the keys
func TestButtonInk(t *testing.T) {
	last := int32(0)
	for _, unit := range []int32{40, 59, 123} {
		f := openTestFonts(t, unit)
		ink := f.buttonInk()
		if ink <= last {
			t.Errorf("unit %d: button ink %d, want more than %d", unit, ink, last)
		}
		last = ink
		for _, g := range []string{"⇒", "⇐", "⇑"} {
			gi, ok := TTF3GlyphInk(f.iconFont(g), []rune(g)[0])
			if h := int32(math.Round(float64(gi.MaxY - gi.MinY))); !ok || h < ink-1 || h > ink+1 {
				t.Errorf("unit %d: %U ink %d, A's %d", unit, []rune(g)[0], h, ink)
			}
		}
		f.hasPromptfont = false
		if got := f.buttonInk(); got != 0 {
			t.Errorf("unit %d without Promptfont: %d, want 0", unit, got)
		}
		f.hasPromptfont = true
	}
}

func TestHintMarkH(t *testing.T) {
	for _, tc := range []struct{ ink, chip, status, want int32 }{
		{14, 12, 20, 14}, // the legend's button size
		{30, 12, 23, 23}, // no taller than the bar
		{0, 12, 20, 12},  // no Promptfont: the chips' height
	} {
		if got := hintMarkH(tc.ink, tc.chip, tc.status); got != tc.want {
			t.Errorf("hintMarkH(%d, %d, %d) = %d, want %d", tc.ink, tc.chip, tc.status, got, tc.want)
		}
	}
}

// TestPillBox: a pill sits on the bar's center line, its padding and gap grow with the text,
// and it never outgrows the bar.
func TestPillBox(t *testing.T) {
	for _, c := range []struct {
		pad, statusH, tw, th int32
		want                 FRect
		gap                  int32
	}{
		{4, 20, 40, 12, FRect{X: 9, Y: 6, W: 48, H: 16}, 4},    // key 40
		{4, 23, 50, 17, FRect{X: 9, Y: 5, W: 60, H: 21}, 6},    // key 59, odd bar
		{8, 49, 90, 35, FRect{X: 9, Y: 11, W: 110, H: 43}, 14}, // key 123
		{0, 20, 40, 30, FRect{X: 9, Y: 0, W: 58, H: 20}, 12},   // taller than the bar: capped
	} {
		got, gap := pillBox(9, c.pad, c.statusH, c.tw, c.th)
		if got != c.want || gap != c.gap {
			t.Errorf("pad %d, bar %d, text %dx%d: got %+v gap %d, want %+v gap %d",
				c.pad, c.statusH, c.tw, c.th, got, gap, c.want, c.gap)
		}
	}
}

// TestPillRow: pills follow each other a gap apart, and the room after the last
// one starts the same distance on at every size.
func TestPillRow(t *testing.T) {
	boxes, end := pillRow(4, 20, [][2]int32{{40, 12}, {30, 12}})
	if len(boxes) != 2 || boxes[0].X != 4 || boxes[1].X != 56 || end != 56+38+pillHintGap {
		t.Errorf("key 40: %+v end %d", boxes, end)
	}
	boxes, end = pillRow(4, 49, [][2]int32{{100, 35}, {80, 35}})
	if len(boxes) != 2 || boxes[1].X != 4+120+14 || end != 138+100+pillHintGap {
		t.Errorf("key 123: %+v end %d", boxes, end)
	}
	if boxes, end = pillRow(4, 20, nil); len(boxes) != 0 || end != 4 {
		t.Errorf("no pills: %+v end %d, want 4", boxes, end)
	}
}

// TestPillsFitBar: with the real fonts, from the smallest key to the largest, a pill
// is taller and wider than its text, no taller than the bar, and on the hint clock's line.
func TestPillsFitBar(t *testing.T) {
	for _, unit := range []int32{minUnitSize, 49, 59, 81, 123, 300, maxUnitSize} {
		f := openTestFonts(t, unit)
		statusH := statusHeight(unit)
		tw, th := TTF3GetStringSize(f.fontSmall, "ALT-TAB")
		box, _ := pillBox(0, 4, statusH, tw, th)
		if box.H <= float32(th) || box.H > float32(statusH) || box.W <= float32(tw) {
			t.Errorf("key %d: pill %+v for text %dx%d in a %d px bar", unit, box, tw, th, statusH)
		}
		clockH := hintMarkH(f.buttonInk(), 0, statusH)
		mid := float32(4) + float32(statusH)/2 // drawHint's line: its clock's top is int32(mid)-clockH/2
		if got, want := box.Y+box.H/2, float32(int32(mid)-clockH/2)+float32(clockH)/2; got-want > 1 || want-got > 1 {
			t.Errorf("key %d: pill center %.1f, hint clock center %.1f", unit, got, want)
		}
	}
}

// A change on a window that is up needs one frame. It never cancels a show's frames.
func TestMarkFrame(t *testing.T) {
	r := &Renderer{}
	r.MarkFrame()
	if r.dirtyFrames != 1 {
		t.Errorf("%d frames due, want 1", r.dirtyFrames)
	}
	r.MarkDirty()
	r.MarkFrame()
	if r.dirtyFrames != 3 {
		t.Errorf("%d frames due after a show, want 3", r.dirtyFrames)
	}
}

// A part of the window that was covered needs a new frame. Other events draw nothing.
func TestExposedDrawsAgain(t *testing.T) {
	r := &Renderer{}
	w := &sdlWindow{rend: r}
	if w.onEvent(sdlEventFocusGained) || r.dirtyFrames != 0 {
		t.Errorf("a focus event: %d frames due, want 0 and no quit", r.dirtyFrames)
	}
	if w.onEvent(sdlEventExposed) || r.dirtyFrames != 1 {
		t.Errorf("exposed: %d frames due, want 1 and no quit", r.dirtyFrames)
	}
	if !w.onEvent(SDL_EVENT_QUIT) {
		t.Error("a quit event does not quit")
	}
}
