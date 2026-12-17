package main

import (
	"math"
	"testing"
)

// The light themes, their dark counterparts and the colour-blind pair (2026-12)
var newThemes = []string{
	"alucard", "ayu_light", "catppuccin_latte", "colorblind_dark", "colorblind_light", "dayfox",
	"everforest_light", "flexoki_dark", "flexoki_light", "github_dark", "github_light", "gruvbox_light",
	"kanagawa_lotus", "modus_operandi", "modus_vivendi", "morning_mist", "morning_sun", "rose_pine_dawn",
	"selenized_dark", "tokyo_night_day", "zenburn",
}

// Each new theme meets the contrast floors as the renderer draws it: labels 7:1 on every key fill
// and on the background (status bar), Shift marks 4.5:1 and glyphs 3:1 on every key fill; the cursor
// 3:1 from the keys with a 4.5:1 label, also on the popup's selected accent; armed pills 4.5:1; the
// blink 2:1 from the keys with its label 4.5:1; the key shadow 1.3:1 from the background. The older
// themes are not held to these. (Glyphs on the cursor's key are faint in every theme: not checked.)
func TestNewThemesReadable(t *testing.T) {
	for _, name := range newThemes {
		th, ok := Themes[name]
		if !ok {
			t.Errorf("%s: missing", name)
			continue
		}
		floor := func(what string, a, b Color, want float64) {
			if got := contrastRatio(a, b); got < want {
				t.Errorf("%s: %s %.2f:1, want %.1f", name, what, got, want)
			}
		}
		for _, fill := range []Color{th.KeyBg, th.FnKeyBg, th.ModifierBg} {
			floor("key text", th.KeyText, fill, 7)
			floor("Shift mark", th.ModifierText, fill, 4.5)
			floor("glyph", th.GlyphColor, fill, 3)
		}
		floor("status bar text", th.KeyText, th.Bg, 7)
		floor("key shadow", shadowColor(th), th.Bg, 1.3)
		floor("cursor on the keys", th.HighlightBg, th.KeyBg, 3)
		cursorText := readableText(c(255, 255, 255), th.HighlightBg)
		floor("cursor label", cursorText, th.HighlightBg, 4.5)
		floor("popup selected accent", readableText(c(255, 255, 255), th.AccentHighlightBg), th.AccentHighlightBg, 4.5)
		floor("armed pill", th.ModifierActiveText, th.ModifierActiveBg, 4.5)
		blink := flashColor(th)
		floor("blink on the keys", blink, th.KeyBg, 2)
		floor("blink label", readableText(cursorText, blink), blink, 4.5)
		floor("popup text", th.AccentPopupText, th.AccentPopupBg, 7)
	}
}

// machado holds Machado et al. 2009 full-severity dichromacy matrices (linear RGB)
var machado = map[string][3][3]float64{
	"protanopia":   {{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}},
	"deuteranopia": {{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.011820, 0.042940, 0.968881}},
	"tritanopia":   {{1.255528, -0.076749, -0.178779}, {-0.078411, 0.930809, 0.147602}, {0.004733, 0.691367, 0.303900}},
}

// simLab is a colour as a dichromat sees it, in CIE Lab
func simLab(col Color, m [3][3]float64) [3]float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	in := [3]float64{lin(col.R), lin(col.G), lin(col.B)}
	var rgb [3]float64
	for i := range 3 {
		rgb[i] = math.Max(0, math.Min(1, m[i][0]*in[0]+m[i][1]*in[1]+m[i][2]*in[2]))
	}
	x := (0.4124*rgb[0] + 0.3576*rgb[1] + 0.1805*rgb[2]) / 0.95047
	y := 0.2126*rgb[0] + 0.7152*rgb[1] + 0.0722*rgb[2]
	z := (0.0193*rgb[0] + 0.1192*rgb[1] + 0.9505*rgb[2]) / 1.08883
	f := func(v float64) float64 {
		if v > 0.008856 {
			return math.Cbrt(v)
		}
		return 7.787*v + 16.0/116
	}
	return [3]float64{116*f(y) - 16, 500 * (f(x) - f(y)), 200 * (f(y) - f(z))}
}

// The colour-blind themes keep the cursor, an armed modifier and the blink apart for all three
// dichromacies (Lab distance 30 or more; gruvbox's cursor and armed pill are 4 apart for deuteranopia)
func TestColorblindThemesDistinct(t *testing.T) {
	for _, name := range []string{"colorblind_dark", "colorblind_light"} {
		th := Themes[name]
		parts := map[string]Color{"cursor": th.HighlightBg, "armed": th.ModifierActiveBg, "blink": flashColor(th)}
		pairs := [][2]string{{"cursor", "armed"}, {"cursor", "blink"}, {"armed", "blink"}}
		for kind, m := range machado {
			for _, p := range pairs {
				a, b := simLab(parts[p[0]], m), simLab(parts[p[1]], m)
				if d := math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2])); d < 30 {
					t.Errorf("%s, %s: %s and %s %.0f apart, want 30", name, kind, p[0], p[1], d)
				}
			}
		}
	}
}
