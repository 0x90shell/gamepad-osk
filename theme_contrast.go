package main

// How well a theme's parts stand out from each other

import "slices"

// contrastCheck is one pair of colors in a theme and the contrast it should have
type contrastCheck struct {
	part      string // the theme part to change when it is low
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
		{"text", "text on the keys", fills(t.KeyText), 7},
		{"text", "text on the background", contrastRatio(t.KeyText, t.Bg), 7},
		{"text", "text in the accent popup", contrastRatio(t.AccentPopupText, t.AccentPopupBg), 7},
		{"cursor", "the cursor on the keys", contrastRatio(t.HighlightBg, t.KeyBg), 3},
		{"cursor", "text on the cursor", contrastRatio(cursorText, t.HighlightBg), 4.5},
		{"cursor", "the chosen accent", contrastRatio(readableText(white, t.AccentHighlightBg), t.AccentHighlightBg), 4.5},
		{"small_text", "small text on the keys", fills(t.ModifierText), 4.5},
		{"shift_on", "text on Shift when on", contrastRatio(t.ModifierActiveText, t.ModifierActiveBg), 4.5},
		{"icons", "icons on the keys", fills(t.GlyphColor), 3},
		{"blink", "the blink on the keys", contrastRatio(blink, t.KeyBg), 2},
		{"blink", "text on the blink", contrastRatio(readableText(cursorText, blink), blink), 4.5},
		{"shadow", "the shadow on the background", contrastRatio(shadowColor(t), t.Bg), 1.3},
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

// partContrast is how near each check of one part comes to what it needs, 1 or more when it has it: the contrast
// wanted, or the base's where that is lower
func partContrast(t, base Theme, part string) []float64 {
	var out []float64
	was := contrastChecks(base)
	for i, ch := range contrastChecks(t) {
		if ch.part == part {
			out = append(out, ch.got/min(ch.want, was[i].got))
		}
	}
	if part == "cursor" { // the check above is for the normal keys only
		for _, fill := range []Color{t.FnKeyBg, t.ModifierBg} {
			out = append(out, contrastRatio(t.HighlightBg, fill)/minThemeCursor)
		}
	}
	return out
}

// fixContrast makes the parts that are hard to see lighter or darker, as little as it takes. It leaves the keys and
// the background alone. A part that cannot stand out from both gets as near as it can, but what was easy to see
// only gets harder when the keyboard could not be used otherwise. A theme that can be used stays so.
func fixContrast(ct customTheme) customTheme {
	base := builtinThemes[ct.base]
	ct = ct.clone()
	for _, p := range themeParts {
		t := ct.theme("")
		was, why := partContrast(t, base, p.key), unusableTheme(t)
		if len(was) == 0 || slices.Min(was) >= 1 {
			continue
		}
		hsl := toHSL(p.get(t))
		best, bestCol := min(slices.Min(was)*1.05, 0.999), Color{} // a smaller gain is not worth a change, unless it is enough
		for d := 1; d <= 100 && best < 1; d++ {
			for _, l := range []int{hsl[2] - d, hsl[2] + d} {
				if l < 0 || l > 100 {
					continue
				}
				col := fromHSL([3]int{hsl[0], hsl[1], l})
				try := t
				p.set(&try, col)
				now := partContrast(try, base, p.key)
				harder := false
				for i := range now {
					harder = harder || was[i] >= 1 && now[i] < 1
				}
				whyNow := unusableTheme(try)
				if why == "" && whyNow != "" || harder && (why == "" || whyNow == why) {
					continue
				}
				if got := min(slices.Min(now), 1); got > best {
					best, bestCol = got, col
				}
			}
		}
		if bestCol != (Color{}) {
			ct.parts[p.key] = bestCol
		}
	}
	return ct
}
