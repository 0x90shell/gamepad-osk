package main

// The user's own themes: one file each in the themes folder beside the config,
// a built-in theme's name and the colors that differ from it.

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const themeFileExt = ".theme"

const maxThemeFile = 64 << 10 // bytes

// themePart is a color a theme file can set. One color stands for every
// field of Theme that should match it.
type themePart struct {
	key string
	get func(t Theme) Color
	set func(t *Theme, col Color)
}

var themeParts = []themePart{
	{"background", func(t Theme) Color { return t.Bg }, func(t *Theme, col Color) { t.Bg = col }},
	{"keys", func(t Theme) Color { return t.KeyBg }, func(t *Theme, col Color) { t.KeyBg, t.AccentPopupBg = col, col }},
	{"special_keys", func(t Theme) Color { return t.ModifierBg }, func(t *Theme, col Color) { t.ModifierBg, t.FnKeyBg = col, col }},
	{"borders", func(t Theme) Color {
		if t.Borderless {
			return t.KeyBg
		}
		return t.KeyBorder
	}, func(t *Theme, col Color) { t.KeyBorder, t.Borderless = col, false }},
	{"text", func(t Theme) Color { return t.KeyText }, func(t *Theme, col Color) { t.KeyText, t.AccentPopupText = col, col }},
	{"small_text", func(t Theme) Color { return t.ModifierText }, func(t *Theme, col Color) { t.ModifierText = col }},
	{"cursor", func(t Theme) Color { return t.HighlightBg }, func(t *Theme, col Color) {
		t.HighlightBg, t.HighlightBorder, t.AccentHighlightBg = col, col, col
	}},
	{"shift_on", func(t Theme) Color { return t.ModifierActiveBg }, func(t *Theme, col Color) {
		t.ModifierActiveBg, t.ModifierActiveText = col, readableText(t.ModifierActiveText, col)
	}},
	{"blink", flashColor, func(t *Theme, col Color) { t.FlashBg = col }},
	{"icons", func(t Theme) Color { return t.GlyphColor }, func(t *Theme, col Color) { t.GlyphColor = col }},
	{"shadow", shadowColor, func(t *Theme, col Color) { t.KeyShadow = col }},
}

func themePartIndex(key string) int {
	return slices.IndexFunc(themeParts, func(p themePart) bool { return p.key == key })
}

// customTheme is a theme file: the built-in theme it starts from and the parts it changes
type customTheme struct {
	base  string
	parts map[string]Color
}

func (ct customTheme) clone() customTheme { return customTheme{ct.base, maps.Clone(ct.parts)} }

func (ct customTheme) equal(o customTheme) bool {
	return ct.base == o.base && maps.Equal(ct.parts, o.parts)
}

func (ct customTheme) theme(name string) Theme {
	t := builtinThemes[ct.base]
	t.Name = name
	for _, p := range themeParts {
		if col, ok := ct.parts[p.key]; ok {
			p.set(&t, col)
		}
	}
	return t
}

var (
	themeFileNotes []string // what the last config load found wrong in the theme files
	builtinThemes  = maps.Clone(Themes)
	customThemes   = map[string]customTheme{} // those in Themes that came from a file or the settings window
	badThemeFiles  = map[string]bool{}        // names of files that could not be used, so a new theme does not overwrite one
	themeNameRe    = regexp.MustCompile(`^[a-z0-9_]+$`)
)

// themesDir is the themes folder for a config file
func themesDir(config string) string { return filepath.Join(filepath.Dir(config), "themes") }

func hexColor(col Color) string { return fmt.Sprintf("#%02x%02x%02x", col.R, col.G, col.B) }

func parseHexColor(s string) (Color, bool) {
	digits, ok := strings.CutPrefix(s, "#")
	if !ok || len(digits) != 6 {
		return Color{}, false
	}
	n, err := strconv.ParseUint(digits, 16, 32)
	if err != nil {
		return Color{}, false
	}
	return Color{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}, true //nolint:gosec // G115: one byte each
}

// parseTheme reads a theme file. A bad line is skipped with a note; without a
// good base there is no theme.
func parseTheme(data string) (customTheme, []string, error) {
	ct := customTheme{parts: map[string]Color{}}
	var notes []string
	n := 0
	for raw := range strings.Lines(data) {
		n++
		line := iniLine(raw)
		if line == "" || line[0] == '#' {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		key, val = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(val)
		if i := strings.Index(strings.ReplaceAll(val, "\t", " "), " #"); i > 0 {
			val = strings.TrimSpace(val[:i]) // a comment
		}
		col, isColor := parseHexColor(val)
		switch {
		case !ok:
			notes = append(notes, fmt.Sprintf("line %d: %q is not key = value", n, line))
		case key == "base":
			ct.base = strings.ToLower(val)
		case themePartIndex(key) < 0:
			notes = append(notes, fmt.Sprintf("line %d: unknown key %q", n, key))
		case !isColor:
			notes = append(notes, fmt.Sprintf("line %d: %s = %q is not a color such as #2e3440", n, key, val))
		default:
			ct.parts[key] = col
		}
	}
	if _, ok := builtinThemes[ct.base]; !ok {
		return ct, notes, fmt.Errorf("base = %q is not a built-in theme", ct.base)
	}
	return ct, notes, nil
}

func formatTheme(ct customTheme) []byte {
	var b strings.Builder
	b.WriteString("base = " + ct.base + "\n")
	for _, p := range themeParts {
		if col, ok := ct.parts[p.key]; ok {
			b.WriteString(p.key + " = " + hexColor(col) + "\n")
		}
	}
	return []byte(b.String())
}

// loadCustomThemes puts the themes of a folder in place of those loaded before
// and returns what is wrong in the files. Call it before the theme's name is checked.
func loadCustomThemes(dir string) (notes []string) {
	for name := range customThemes {
		delete(Themes, name)
	}
	clear(customThemes)
	clear(badThemeFiles)
	defer sortThemes()
	files, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			notes = append(notes, fmt.Sprintf("cannot read the themes folder: %v", err))
		}
		return notes
	}
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), themeFileExt)
		if !ok || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, f.Name())
		ct, bad, err := readTheme(path, name)
		for _, n := range bad {
			notes = append(notes, "theme "+path+" "+n)
		}
		if err != nil {
			badThemeFiles[name] = true
			notes = append(notes, fmt.Sprintf("theme %s not used: %v", path, err))
			continue
		}
		setCustomTheme(name, ct)
		if why := unusableTheme(Themes[name]); why != "" {
			notes = append(notes, "theme "+path+" is hard to use: "+why)
		}
	}
	return notes
}

func readTheme(path, name string) (customTheme, []string, error) {
	if !themeNameRe.MatchString(name) {
		return customTheme{}, nil, errors.New("a theme's file name can only have a-z, 0-9 and _")
	}
	if _, ok := builtinThemes[name]; ok {
		return customTheme{}, nil, fmt.Errorf("%s is a built-in theme", name)
	}
	if st, err := os.Stat(path); err != nil {
		return customTheme{}, nil, err
	} else if !st.Mode().IsRegular() {
		return customTheme{}, nil, errors.New("it is not a file")
	} else if st.Size() > maxThemeFile {
		return customTheme{}, nil, errors.New("it is too large for a theme file")
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file in the user's config folder
	if err != nil {
		return customTheme{}, nil, err
	}
	return parseTheme(string(data))
}

func setCustomTheme(name string, ct customTheme) {
	customThemes[name] = ct
	Themes[name] = ct.theme(name)
}

// sortThemes lists the themes to choose from by name, the user's own first
func sortThemes() {
	themeOrder = append(slices.Sorted(maps.Keys(customThemes)), slices.Sorted(maps.Keys(builtinThemes))...)
}

func writeThemeFile(dir, name string, ct customTheme) error {
	if err := mkdirOwned(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, name+themeFileExt)
	_, err := os.Stat(path)
	if err := writeConfigFile(path, formatTheme(ct)); err != nil {
		return err
	}
	if os.IsNotExist(err) {
		ownBySudoUser(path)
	}
	return nil
}

func removeThemeFile(dir, name string) error {
	if err := os.Remove(filepath.Join(dir, name+themeFileExt)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// toHSL gives a color's hue (0 to 359), saturation and lightness (0 to 100)
func toHSL(col Color) [3]int {
	r, g, b := float64(col.R)/255, float64(col.G)/255, float64(col.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l, d := (hi+lo)/2, hi-lo
	if d == 0 {
		return [3]int{0, 0, int(math.Round(l * 100))}
	}
	s := d / (1 - math.Abs(2*l-1))
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return [3]int{int(math.Round(h*60)) % 360, int(math.Round(s * 100)), int(math.Round(l * 100))}
}

func fromHSL(v [3]int) Color {
	h, s, l := float64(v[0]), float64(v[1])/100, float64(v[2])/100
	a := s * min(l, 1-l)
	channel := func(n float64) uint8 {
		k := math.Mod(n+h/30, 12)
		return uint8(math.Round(255 * (l - a*max(-1, min(k-3, 9-k, 1)))))
	}
	return Color{R: channel(0), G: channel(8), B: channel(4), A: 255}
}
