package main

// How well a theme's parts stand out from each other

// contrastCheck is one pair of colors in a theme and the contrast it should have
type contrastCheck struct {
	what      string // for the settings window: "Hard to see: ..."
	got, want float64
}

func (c contrastCheck) low() bool { return c.got < c.want }

// contrastChecks lists the pairs that make a theme readable. The newer built-in themes meet every one:
// labels 7:1 on every key fill and on the background (status bar), Shift marks 4.5:1 and glyphs 3:1 on every
// key fill (so the renderer's glyph nudge leaves them as set); the cursor 3:1 from the keys with a 4.5:1 label,
// also on the popup's selected accent; armed pills 4.5:1; the blink 2:1 from the keys with its label 4.5:1; the
// key shadow 1.3:1 from the background.
func contrastChecks(t Theme) []contrastCheck {
	fills := func(col Color) float64 { // the worst of the key fills
		return min(contrastRatio(col, t.KeyBg), contrastRatio(col, t.FnKeyBg), contrastRatio(col, t.ModifierBg))
	}
	white := c(255, 255, 255)
	cursorText, blink := readableText(white, t.HighlightBg), flashColor(t)
	return []contrastCheck{
		{"text on the keys", fills(t.KeyText), 7},
		{"text on the background", contrastRatio(t.KeyText, t.Bg), 7},
		{"text in the accent popup", contrastRatio(t.AccentPopupText, t.AccentPopupBg), 7},
		{"the cursor on the keys", contrastRatio(t.HighlightBg, t.KeyBg), 3},
		{"text on the cursor", contrastRatio(cursorText, t.HighlightBg), 4.5},
		{"the chosen accent", contrastRatio(readableText(white, t.AccentHighlightBg), t.AccentHighlightBg), 4.5},
		{"small text on the keys", fills(t.ModifierText), 4.5},
		{"text on Shift when on", contrastRatio(t.ModifierActiveText, t.ModifierActiveBg), 4.5},
		{"icons on the keys", fills(t.GlyphColor), 3},
		{"the blink on the keys", contrastRatio(blink, t.KeyBg), 2},
		{"text on the blink", contrastRatio(readableText(cursorText, blink), blink), 4.5},
		{"the shadow on the background", contrastRatio(shadowColor(t), t.Bg), 1.3},
	}
}

// contrastWarnings names the pairs that are too close in t and got worse than in its base
func contrastWarnings(t, base Theme) []string {
	var out []string
	was := contrastChecks(base)
	for i, ch := range contrastChecks(t) {
		if ch.low() && ch.got < was[i].got {
			out = append(out, ch.what)
		}
	}
	return out
}

// Under these the keyboard cannot be used, not even to change the theme back
const (
	minThemeText   = 3
	minThemeCursor = 1.5
)

// unusableTheme says why nobody could type with t, "" when they can
func unusableTheme(t Theme) string {
	for _, fill := range []Color{t.KeyBg, t.FnKeyBg, t.ModifierBg, t.Bg} {
		if contrastRatio(t.KeyText, fill) < minThemeText {
			return "The text is too close to the keys or the background."
		}
	}
	for _, fill := range []Color{t.KeyBg, t.FnKeyBg, t.ModifierBg} {
		if contrastRatio(t.HighlightBg, fill) < minThemeCursor {
			return "The cursor is too close to the keys."
		}
	}
	return ""
}
