package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// noCustomThemes leaves the built-in themes alone after a test
func noCustomThemes(t *testing.T) {
	t.Helper()
	reset := func() { loadCustomThemes(filepath.Join(t.TempDir(), "none")) }
	reset()
	t.Cleanup(func() {
		loadCustomThemes("/nonexistent")
		if len(Themes) != len(builtinThemes) || len(themeOrder) != len(builtinThemes) {
			t.Errorf("custom themes left behind: %d themes, %d in order", len(Themes), len(themeOrder))
		}
	})
}

func writeThemes(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadCustomThemes(t *testing.T) {
	noCustomThemes(t)
	dir := t.TempDir()
	writeThemes(t, dir, map[string]string{
		"my_blue.theme":  "\ufeff# mine\nbase = Nord # a comment\nkeys=#102030\ncursor = #FFcc00\t# yellow\n\n",
		"half.theme":     "base = dark\nkeys = blue\ncolour = #ffffff\nnonsense\ntext = #12345\nicons = #aabbcc\n",
		"nobase.theme":   "keys = #102030\n",
		"dark.theme":     "base = nord\n",
		"Bad Name.theme": "base = nord\n",
		"notes.txt":      "base = nord\n",
		".x.theme":       "base = nord\n",
		"big.theme":      "base = nord\n" + strings.Repeat("#", maxThemeFile),
	})
	if err := os.Mkdir(filepath.Join(dir, "folder.theme"), 0o700); err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(loadCustomThemes(dir), "\n")

	got := Themes["my_blue"]
	want := Themes["nord"]
	want.Name, want.KeyBg, want.AccentPopupBg = "my_blue", c(16, 32, 48), c(16, 32, 48)
	want.HighlightBg, want.HighlightBorder, want.AccentHighlightBg = c(255, 204, 0), c(255, 204, 0), c(255, 204, 0)
	if got != want {
		t.Errorf("my_blue = %+v\nwant %+v", got, want)
	}
	if h := Themes["half"]; h.GlyphColor != c(0xaa, 0xbb, 0xcc) || h.KeyBg != Themes["dark"].KeyBg {
		t.Errorf("half: a bad line must not stop the good ones: %+v", h)
	}
	if len(customThemes) != 2 || Themes["dark"].Name != "dark" || Themes["dark"].Bg != builtinThemes["dark"].Bg {
		t.Errorf("custom themes %v, want my_blue and half", customThemes)
	}
	if !slices.Equal(themeOrder[:2], []string{"half", "my_blue"}) || !slices.IsSorted(themeOrder[2:]) || len(themeOrder) != len(builtinThemes)+2 {
		t.Errorf("themeOrder: %d names, starts %v, want the custom themes first, each part by name", len(themeOrder), themeOrder[:4])
	}
	for _, s := range []string{`half.theme line 2: keys = "blue"`, `half.theme line 3: unknown key "colour"`,
		`half.theme line 4: "nonsense"`, `half.theme line 5: text`, "nobase.theme not used", "dark.theme not used: dark is a built-in",
		"Bad Name.theme not used", "folder.theme not used: it is not a file", "big.theme not used: it is too large"} {
		if !strings.Contains(notes, s) {
			t.Errorf("no note has %q in:\n%s", s, notes)
		}
	}
	if strings.Contains(notes, "my_blue") || strings.Contains(notes, "notes.txt") || strings.Contains(notes, ".x.") {
		t.Errorf("a note on a good or other file:\n%s", notes)
	}
	if n := loadCustomThemes(filepath.Join(dir, "none")); len(n) != 0 || len(Themes) != len(builtinThemes) {
		t.Errorf("no folder: notes %v, %d themes", n, len(Themes))
	}
}

// Every part reads back what it set, in a file and in the theme
func TestThemePartsRoundTrip(t *testing.T) {
	ct := customTheme{base: "light", parts: map[string]Color{}}
	for i, p := range themeParts {
		ct.parts[p.key] = c(uint8(10*i+1), 2, 3)
	}
	got, notes, err := parseTheme(string(formatTheme(ct)))
	if err != nil || len(notes) > 0 || !got.equal(ct) {
		t.Errorf("read back %+v, notes %v, error %v; want %+v", got, notes, err, ct)
	}
	th := got.theme("x")
	for _, p := range themeParts {
		if p.get(th) != ct.parts[p.key] {
			t.Errorf("%s = %v, want %v", p.key, p.get(th), ct.parts[p.key])
		}
	}
	if th.FnKeyBg != th.ModifierBg {
		t.Errorf("special_keys leaves the function keys at %v, want %v", th.FnKeyBg, th.ModifierBg)
	}
	if th.Borderless || contrastRatio(th.ModifierActiveText, th.ModifierActiveBg) < minTextContrast {
		t.Errorf("a border color shows the borders, and Shift's text stays readable: %+v", th)
	}
}

func TestThemeFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gamepad-osk", "themes")
	ct := customTheme{base: "nord", parts: map[string]Color{"keys": c(1, 2, 3)}}
	if err := writeThemeFile(dir, "custom_1", ct); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "custom_1.theme")); string(b) != "base = nord\nkeys = #010203\n" { //nolint:gosec // G304: test file
		t.Errorf("file: %q", b)
	}
	for range 2 { // a file already gone is no error
		if err := removeThemeFile(dir, "custom_1"); err != nil {
			t.Error(err)
		}
	}
	if f, _ := os.ReadDir(dir); len(f) != 0 {
		t.Errorf("left in the folder: %v", f)
	}
}

func TestHSL(t *testing.T) {
	for _, tc := range []struct {
		col Color
		hsl [3]int
	}{
		{c(255, 0, 0), [3]int{0, 100, 50}}, {c(0, 255, 0), [3]int{120, 100, 50}}, {c(0, 0, 255), [3]int{240, 100, 50}},
		{c(255, 255, 0), [3]int{60, 100, 50}}, {c(255, 0, 255), [3]int{300, 100, 50}},
		{c(0, 0, 0), [3]int{0, 0, 0}}, {c(255, 255, 255), [3]int{0, 0, 100}},
	} {
		if got := toHSL(tc.col); got != tc.hsl {
			t.Errorf("toHSL(%v) = %v, want %v", tc.col, got, tc.hsl)
		}
		if got := fromHSL(tc.hsl); got != tc.col {
			t.Errorf("fromHSL(%v) = %v, want %v", tc.hsl, got, tc.col)
		}
	}
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 4 }
	for name, th := range Themes {
		for _, p := range themeParts {
			a := p.get(th)
			if b := fromHSL(toHSL(a)); !near(a.R, b.R) || !near(a.G, b.G) || !near(a.B, b.B) {
				t.Errorf("%s %s: %v comes back as %v", name, p.key, a, b)
			}
		}
	}
}

// Save never refuses a color change because of the theme it started from
func TestBuiltinThemesUsable(t *testing.T) {
	for name, th := range builtinThemes {
		if why := unusableTheme(th); why != "" {
			t.Errorf("%s: %s", name, why)
		}
		if th.Name != name {
			t.Errorf("%s is named %q", name, th.Name)
		}
	}
	bad := Themes["dark"]
	bad.KeyText = bad.KeyBg
	if unusableTheme(bad) == "" {
		t.Error("text in the keys' color passes")
	}
	bad = Themes["dark"]
	bad.HighlightBg = bad.KeyBg
	if unusableTheme(bad) == "" {
		t.Error("a cursor in the keys' color passes")
	}
	for _, fill := range []func(*Theme) *Color{func(t *Theme) *Color { return &t.FnKeyBg }, func(t *Theme) *Color { return &t.ModifierBg }} {
		white := c(255, 255, 255)
		bad = Theme{KeyText: c(0, 0, 0), Bg: white, KeyBg: white, FnKeyBg: white, ModifierBg: white, HighlightBg: c(200, 120, 0)}
		*fill(&bad) = bad.HighlightBg
		if !strings.Contains(unusableTheme(bad), "cursor") {
			t.Error("a cursor in the color of Shift or the F keys passes")
		}
	}
	bad = Themes["dark"]
	bad.Bg = bad.KeyText
	if unusableTheme(bad) == "" {
		t.Error("text in the background's color passes")
	}
}

// The config may name a theme from the folder beside it
func TestConfigNamesCustomTheme(t *testing.T) {
	isolateConfig(t)
	noCustomThemes(t)
	writeThemes(t, themesDir(UserConfigPath()), map[string]string{"mine.theme": "base = nord\nbad\n"})
	writeThemes(t, filepath.Dir(UserConfigPath()), map[string]string{"config": "[theme]\nname = mine\n"})
	cfg := ReadConfig("")
	if cfg.Theme.Name != "mine" || GetTheme("mine").Name != "mine" || len(checkConfig(cfg)) != 0 {
		t.Errorf("theme %q: %v", cfg.Theme.Name, checkConfig(cfg))
	}
	if len(themeFileNotes) != 1 {
		t.Errorf("notes for --setup: %v", themeFileNotes)
	}

	other := filepath.Join(t.TempDir(), "other")
	writeThemes(t, filepath.Dir(other), map[string]string{"other": "[theme]\nname = couch\n"})
	writeThemes(t, themesDir(other), map[string]string{"couch.theme": "base = nord\n"})
	if cfg := ReadConfig(other); len(checkConfig(cfg)) != 0 {
		t.Errorf("--config: %v", checkConfig(cfg))
	}
	if _, ok := Themes["mine"]; ok {
		t.Error("--config: the user config's themes are still there")
	}
}

// colorsState is a window on the Colors page
func colorsState(t *testing.T) (*settingsState, *fakeStore) {
	t.Helper()
	noCustomThemes(t)
	s, st := savingState(t)
	s.page = pageColors
	return s, st
}

func focusRow(t *testing.T, s *settingsState, key string) {
	t.Helper()
	i := slices.IndexFunc(s.pageRows(), func(r settingsRow) bool { return r.key == key })
	if i < 0 {
		t.Fatalf("no row %q on page %d", key, s.page)
	}
	s.focus[s.page] = i
}

func press(t *testing.T, s *settingsState, key string, in settingsInput) {
	t.Helper()
	focusRow(t, s, key)
	s.apply(in)
}

func TestColorsPageEditsBuiltin(t *testing.T) {
	s, st := colorsState(t)
	base := s.cfg.Theme.Name
	if s.changed() {
		t.Fatal("changed before any input")
	}
	press(t, s, "part", settingsInput{dx: 1})
	if themeParts[s.colors.part].key != "keys" || s.changed() {
		t.Fatalf("part right: %s, changed %v", themeParts[s.colors.part].key, s.changed())
	}
	old := Themes[base].KeyBg
	press(t, s, "lightness", settingsInput{dx: 1, fine: true})
	got := Themes["custom_1"]
	if s.cfg.Theme.Name != "custom_1" || got.KeyBg == old || got.AccentPopupBg != got.KeyBg {
		t.Fatalf("theme %q, keys %v (was %v)", s.cfg.Theme.Name, got.KeyBg, old)
	}
	if Themes[base].KeyBg != old || got.Bg != Themes[base].Bg {
		t.Error("the built-in theme or another part changed")
	}
	if !s.changed() || s.titleNote() != unsavedNote {
		t.Error("an edit is not shown as unsaved")
	}
	press(t, s, "lightness", settingsInput{dx: 1})
	if len(customThemes) != 1 {
		t.Errorf("a second change made another theme: %v", customThemes)
	}
	if !s.save() || strings.Join(st.log, ", ") != "write custom_1, config" || st.file.cfg.Theme.Name != "custom_1" {
		t.Errorf("save: %v, config names %q", st.log, st.file.cfg.Theme.Name)
	}
	if s.changed() {
		t.Error("still changed after Save")
	}

	// a change of colors only: the config is left alone, the keyboard restarts
	st.log, st.kb = nil, true
	press(t, s, "hue", settingsInput{dx: 1})
	press(t, s, "saturation", settingsInput{dx: 1})
	if s.colors.savedTheme("custom_1") == Themes["custom_1"] {
		t.Error("the window would wear the edit before Save")
	}
	if !s.save() || strings.Join(st.log, ", ") != "write custom_1" || st.restarts != 1 {
		t.Errorf("colors only: %v, %d restarts", st.log, st.restarts)
	}
	if s.colors.savedTheme("custom_1") != Themes["custom_1"] {
		t.Error("the window keeps the old colors after Save")
	}
}

// A gray keeps the hue the slider was set to, and the slider shows it
func TestColorsPageGrayHue(t *testing.T) {
	s, _ := colorsState(t)
	s.cfg.Theme.Name = "dark"
	s.colors.setSlider(&s.cfg, 1, 0)
	name := s.cfg.Theme.Name
	press(t, s, "hue", settingsInput{dx: 1})
	h := s.colors.sliders(&s.cfg)[0]
	press(t, s, "hue", settingsInput{dx: 1})
	if got := s.colors.sliders(&s.cfg)[0]; got <= h || s.cfg.Theme.Name != name {
		t.Errorf("hue of a gray: %d then %d", h, got)
	}
	want := s.colors.sliders(&s.cfg)[0]
	press(t, s, "saturation", settingsInput{dx: 1})
	if got := s.colors.sliders(&s.cfg)[0]; got != want {
		t.Errorf("hue %d after adding saturation, want %d", got, want)
	}
}

func TestColorsPageResetPart(t *testing.T) {
	s, _ := colorsState(t)
	base := s.cfg.Theme.Name
	press(t, s, "reset_part", settingsInput{ctl: ctlConfirm})
	if s.changed() {
		t.Error("Reset Part on a built-in theme changed something")
	}
	press(t, s, "lightness", settingsInput{dx: 1})
	press(t, s, "part", settingsInput{dx: 1})
	press(t, s, "lightness", settingsInput{dx: 1})
	press(t, s, "reset_part", settingsInput{dx: 1})
	if len(customThemes["custom_1"].parts) != 2 {
		t.Fatalf("parts %v; right on Reset Part must do nothing", customThemes["custom_1"].parts)
	}
	press(t, s, "reset_part", settingsInput{ctl: ctlConfirm})
	if th := Themes["custom_1"]; th.KeyBg != Themes[base].KeyBg || th.Bg == Themes[base].Bg {
		t.Errorf("after Reset Part: keys %v background %v", th.KeyBg, th.Bg)
	}
}

func TestColorsPageDelete(t *testing.T) {
	s, st := colorsState(t)
	base := s.cfg.Theme.Name
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	if s.changed() {
		t.Fatal("deleted a built-in theme")
	}
	press(t, s, "lightness", settingsInput{dx: 1})
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	if s.changed() || s.cfg.Theme.Name != base {
		t.Fatalf("a new theme deleted before Save leaves %v, theme %q", customThemes, s.cfg.Theme.Name)
	}
	if _, ok := Themes["custom_1"]; ok {
		t.Error("a new theme deleted before Save is still a theme")
	}
	press(t, s, "lightness", settingsInput{dx: 1})
	s.save()
	st.log = nil
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	if len(st.log) != 0 || !s.changed() || slices.Contains(themeOrder, "custom_1") {
		t.Errorf("before Save: wrote %v, changed %v", st.log, s.changed())
	}
	for _, r := range s.rows {
		if r.key == "theme" && slices.Contains(r.choices(&s.cfg), "custom_1") {
			t.Errorf("page %d still offers the deleted theme", r.page)
		}
	}
	press(t, s, "lightness", settingsInput{dx: 1})
	press(t, s, "lightness", settingsInput{dx: 1})
	if s.cfg.Theme.Name != "custom_1" {
		t.Errorf("a new theme took the name %q, want the deleted one's slot", s.cfg.Theme.Name)
	}
	if !s.save() || strings.Join(st.log, ", ") != "write custom_1" || len(st.themes) != 1 {
		t.Errorf("save: %v, files %v", st.log, st.themes)
	}
	st.log = nil
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	if !s.save() || strings.Join(st.log, ", ") != "config, remove custom_1" {
		t.Errorf("save after Delete Theme: %v", st.log)
	}
	if _, ok := Themes["custom_1"]; ok || s.changed() || len(st.themes) != 0 {
		t.Errorf("after Save: custom_1 there %v, changed %v, files %v", ok, s.changed(), st.themes)
	}
}

// The file was changed by hand to use the theme deleted here: it stays
func TestColorsPageDeleteInUse(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	s.save()
	s.cfg.Theme.Name = "nord"
	s.save()
	s.cfg.Theme.Name = "custom_1"
	s.colors.deleteTheme(&s.cfg)
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.Name = "custom_1"
	st.log = nil
	s.save()
	if len(st.themes) != 1 || s.cfg.Theme.Name != "custom_1" || !slices.Contains(themeOrder, "custom_1") {
		t.Errorf("log %v, files %v, theme %q", st.log, st.themes, s.cfg.Theme.Name)
	}
}

// The rest is saved, the theme comes back to the list and the window stays open to say so
func TestColorsPageDeleteFails(t *testing.T) {
	s, st := colorsState(t)
	st.kb = true
	press(t, s, "lightness", settingsInput{dx: 1})
	s.save()
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	st.themeErr = errors.New("read-only folder")
	s.closeNext = true
	s.save()
	if s.dialog == nil || s.dialog.title != notDeletedTitle || s.closing || s.changed() || st.restarts != 2 {
		t.Errorf("dialog %+v, closing %v, changed %v, %d restarts", s.dialog, s.closing, s.changed(), st.restarts)
	}
	if !slices.Contains(themeOrder, "custom_1") {
		t.Error("the theme is not in the list")
	}
}

func TestColorsPageSaveErrors(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	st.themeErr = errors.New("disk full")
	if s.save() || s.dialog == nil || st.writes != 0 || !s.changed() {
		t.Errorf("theme not written: dialog %v, config writes %d", s.dialog, st.writes)
	}
	st.themeErr, s.dialog = nil, nil
	s.colors.part = themePartIndex("text")
	s.colors.setColor(&s.cfg, Themes["custom_1"].KeyBg)
	if s.save() || s.dialog == nil || len(st.log) != 0 || !strings.Contains(s.dialog.lines[0], "Custom 1: The text") {
		t.Errorf("text in the keys' color was saved: %v %v", st.log, s.dialog)
	}
}

// Use File takes the file's theme: the edits of the window's theme go, those of the others stay
func TestColorsPageUseFile(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	st.file.cfg.Theme.Name = "dracula"
	s.save()
	s.pick(useFileChoice)
	if _, ok := Themes["custom_1"]; ok || s.cfg.Theme.Name != "dracula" || s.changed() || slices.Contains(themeOrder, "custom_1") {
		t.Errorf("a new theme: %q, unsaved %v, custom themes %v", s.cfg.Theme.Name, s.changed(), customThemes)
	}

	press(t, s, "lightness", settingsInput{dx: 1})
	s.save()
	was := customThemes["custom_1"]
	s.cfg.Theme.Name = "nord"
	s.save()
	s.cfg.Theme.Name = "custom_1"
	press(t, s, "lightness", settingsInput{dx: 1})
	st.file.cfg.Theme.Name = "dracula"
	s.save()
	s.pick(useFileChoice)
	if got := customThemes["custom_1"]; !got.equal(was) || s.cfg.Theme.Name != "dracula" || s.changed() {
		t.Errorf("a saved theme: %v, want %v; theme %q, unsaved %v", got, was, s.cfg.Theme.Name, s.changed())
	}

	press(t, s, "lightness", settingsInput{dx: 1})
	name := s.cfg.Theme.Name
	st.file.cfg.Theme.Legend = !s.orig.Theme.Legend
	s.cfg.Theme.KeyStyle, st.file.cfg.Theme.KeyStyle = "rounded", "flat"
	s.takeFile(st.file.cfg)
	if s.cfg.Theme.Name != name || !s.changed() {
		t.Errorf("a conflict elsewhere: theme %q, want %q; unsaved %v", s.cfg.Theme.Name, name, s.changed())
	}
	if _, ok := customThemes[name]; !ok {
		t.Error("a conflict elsewhere dropped the new theme")
	}
}

// A theme changed here and in its file: Save asks, and writes nothing until told
func TestThemeFileConflict(t *testing.T) {
	hand := customTheme{base: "nord", parts: map[string]Color{"keys": c(1, 2, 3)}}
	remake := func(s *settingsState) { // deleted, then another one in its slot
		s.colors.deleteTheme(&s.cfg)
		s.cfg.Theme.Name = "gold"
		s.colors.setSlider(&s.cfg, 2, 12)
	}
	for _, tc := range []struct {
		name  string
		saved bool // custom_1 has a file before the edit
		do    func(s *settingsState)
		file  *customTheme // what the file becomes by hand; nil: gone
		asks  bool
		use   bool // the theme is there after Use File
		keep  bool // it has a file after Keep Mine
	}{
		{"edited in both", true, nil, &hand, true, true, true},
		{"edited here, gone there", true, nil, nil, true, false, true},
		{"edited here, broken there", true, nil, &customTheme{}, true, false, true},
		{"new here and there", false, nil, &hand, true, true, true},
		{"deleted here, edited there", true, func(s *settingsState) { s.colors.deleteTheme(&s.cfg) }, &hand, true, true, false},
		{"deleted in both", true, func(s *settingsState) { s.colors.deleteTheme(&s.cfg) }, nil, false, false, false},
		{"made again here, edited there", true, remake, &hand, true, true, true},
		{"made again here, gone there", true, remake, nil, true, false, true},
		{"made again here, broken there", true, remake, &customTheme{}, true, false, true},
		{"new here, broken there", false, nil, &customTheme{}, true, false, true},
	} {
		for _, choice := range []string{useFileChoice, keepMineChoice} {
			t.Run(tc.name+", "+choice, func(t *testing.T) {
				s, st := colorsState(t)
				press(t, s, "lightness", settingsInput{dx: 1})
				if tc.saved {
					s.save()
					press(t, s, "lightness", settingsInput{dx: 1})
				}
				if tc.do != nil {
					tc.do(s)
				}
				mine := customThemes["custom_1"]
				delete(st.themes, "custom_1")
				if tc.file != nil {
					st.themes["custom_1"] = *tc.file
				}
				st.log = nil
				if ok := s.save(); ok == tc.asks {
					t.Fatalf("saved %v, dialog %+v", ok, s.dialog)
				}
				if !tc.asks {
					return
				}
				if s.dialog.kind != dialogConflict || !slices.Contains(s.dialog.lines, "Theme file: Custom 1") || len(st.log) != 0 {
					t.Fatalf("dialog %+v, written %v", s.dialog, st.log)
				}
				s.pick(choice)
				got, have := customThemes["custom_1"]
				file, onDisk := st.themes["custom_1"]
				if choice == keepMineChoice {
					if s.changed() || onDisk != tc.keep || onDisk && !file.equal(mine) {
						t.Errorf("unsaved %v, file %v %v, want %v", s.changed(), onDisk, file, mine)
					}
					return
				}
				if have != tc.use || have && !got.equal(hand) || len(st.log) != 0 || slices.Contains(themeOrder, "custom_1") != tc.use {
					t.Errorf("theme %v %v, written %v", have, got, st.log)
				}
				if want := map[bool]string{true: "custom_1", false: mine.base}[tc.use]; tc.do == nil && s.cfg.Theme.Name != want || s.colors.changed() {
					t.Errorf("theme %q in use, want %q; themes unsaved %v", s.cfg.Theme.Name, want, s.colors.changed())
				}
				if st.log = nil; !s.save() || slices.Contains(st.log, "write custom_1") || slices.Contains(st.log, "remove custom_1") {
					t.Errorf("the next Save: dialog %+v, written %v", s.dialog, st.log)
				}
				if broken := tc.file != nil && tc.file.base == ""; badThemeFiles["custom_1"] != broken {
					t.Errorf("kept from new themes: %v, want %v", !broken, broken)
				}
			})
		}
	}
}

// The config names another theme now and slot 1's theme was made again here: Use File brings the old one back
func TestThemeSlotUndo(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	s.save()
	was := customThemes["custom_1"]
	s.cfg.Theme.Name = "nord"
	s.save()
	s.cfg.Theme.Name = "custom_1"
	s.colors.deleteTheme(&s.cfg)
	s.cfg.Theme.Name = "gold"
	press(t, s, "lightness", settingsInput{dx: 1})
	st.file.cfg.Theme.Name = "dracula"
	if s.save() || s.dialog == nil {
		t.Fatal("Save did not ask")
	}
	s.pick(useFileChoice)
	if !customThemes["custom_1"].equal(was) || s.cfg.Theme.Name != "dracula" || s.changed() {
		t.Errorf("custom_1 %v, want %v; theme %q, unsaved %v", customThemes["custom_1"], was, s.cfg.Theme.Name, s.changed())
	}
}

// The theme file is written, then the config fails: Delete Theme still removes the file
func TestThemeSaveHalfFails(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	st.writeErr = errors.New("read-only file")
	if s.save() || s.dialog == nil || !s.changed() || len(st.themes) != 1 {
		t.Fatalf("dialog %+v, unsaved %v, files %v", s.dialog, s.changed(), st.themes)
	}
	s.dialog, st.writeErr = nil, nil
	press(t, s, "lightness", settingsInput{dx: 1})
	if len(s.themeConflicts()) != 0 {
		t.Error("the window's own write counts as a change by hand")
	}
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	if !s.changed() || !s.save() || len(st.themes) != 0 {
		t.Errorf("after Delete Theme and Save: files %v, dialog %+v", st.themes, s.dialog)
	}
}

// Save refuses to go over to a theme nobody could read, but one already in use does not stop other changes
func TestUnreadableThemePicked(t *testing.T) {
	s, st := colorsState(t)
	setCustomTheme("bad", customTheme{base: "nord", parts: map[string]Color{"text": Themes["nord"].KeyBg}})
	sortThemes()
	s.colors.markSaved()
	s.cfg.Theme.Name = "bad"
	if s.save() || s.dialog == nil || !strings.HasPrefix(s.dialog.lines[0], "Bad: The text") || len(st.log) != 0 {
		t.Fatalf("picked: dialog %+v, written %v", s.dialog, st.log)
	}
	s.dialog, s.orig.Theme.Name, st.file.cfg.Theme.Name = nil, "bad", "bad"
	s.cfg.Theme.Legend = !s.cfg.Theme.Legend
	if !s.save() {
		t.Errorf("another setting was not saved: %+v", s.dialog)
	}
}

// The same change on both sides is no question
func TestThemeFileSame(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	st.themes["custom_1"] = customThemes["custom_1"].clone()
	if !s.save() || s.dialog != nil || s.changed() {
		t.Errorf("dialog %+v, unsaved %v", s.dialog, s.changed())
	}
}

// The config now names the theme made here, whose file is broken: Use File leaves the theme it started from
func TestThemeFileConflictWithConfig(t *testing.T) {
	s, st := colorsState(t)
	s.cfg.Theme.Name = "dracula"
	press(t, s, "lightness", settingsInput{dx: 1})
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.Name = "custom_1"
	st.themes["custom_1"] = customTheme{}
	if s.save() || s.dialog == nil || len(s.dialog.lines) != 2 {
		t.Fatalf("dialog %+v, want the config's theme and the theme file", s.dialog)
	}
	s.pick(useFileChoice)
	if _, ok := customThemes["custom_1"]; ok || s.cfg.Theme.Name != "dracula" {
		t.Errorf("theme %q, want dracula; custom themes %v", s.cfg.Theme.Name, customThemes)
	}
}

// The window reads the theme files beside its save file
func TestWindowReadTheme(t *testing.T) {
	dir := t.TempDir()
	w := &settingsWindow{src: settingsSources{save: filepath.Join(dir, "config")}}
	if _, err := w.readTheme("mine"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no file: %v", err)
	}
	writeThemes(t, themesDir(w.src.save), map[string]string{"mine.theme": "base = nord\nkeys = #010203\n", "bad.theme": "nonsense\n"})
	if ct, err := w.readTheme("mine"); err != nil || ct.base != "nord" || ct.parts["keys"] != c(1, 2, 3) {
		t.Errorf("mine: %+v, %v", ct, err)
	}
	if _, err := w.readTheme("bad"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a broken file: %v", err)
	}
}

func TestContrastWarning(t *testing.T) {
	s, _ := colorsState(t)
	s.cfg.Theme.Name = "github_dark"
	if w := s.colors.warning(&s.cfg); w != "" {
		t.Errorf("a built-in theme: %q", w)
	}
	s.colors.part = themePartIndex("icons")
	s.colors.setColor(&s.cfg, Themes["github_dark"].KeyBg)
	if w := s.colors.warning(&s.cfg); w != "Hard to see: icons on the keys." {
		t.Errorf("icons in the keys' color: %q", w)
	}
	s.colors.part = themePartIndex("text")
	s.colors.setColor(&s.cfg, Themes["github_dark"].KeyBg)
	if w := s.colors.warning(&s.cfg); w != unusableTheme(Themes["custom_1"]) || w == "" {
		t.Errorf("text too: %q, want what Save would say", w)
	}
	// two parts
	s.cfg.Theme.Name = "github_dark"
	s.colors.part = themePartIndex("small_text")
	s.colors.setColor(&s.cfg, Themes["github_dark"].KeyBg)
	s.colors.part = themePartIndex("icons")
	s.colors.setColor(&s.cfg, Themes["github_dark"].KeyBg)
	if w := s.colors.warning(&s.cfg); w != "Hard to see: small text on the keys and 1 more." {
		t.Errorf("small text and icons: %q", w)
	}
	// a weak spot the base has is not the user's doing
	dark := Themes["light"]
	if n := contrastWarnings(dark, dark); len(n) != 0 {
		t.Errorf("a theme against itself: %v", n)
	}
}

// Fix Contrast changes only the parts that are hard to see, no more than it takes, and keeps their hue
func TestFixContrast(t *testing.T) {
	noCustomThemes(t)
	hex := func(s string) Color {
		col, ok := parseHexColor(s)
		if !ok {
			t.Fatal(s)
		}
		return col
	}
	for _, ch := range contrastChecks(Themes["dark"]) {
		if themePartIndex(ch.part) < 0 {
			t.Errorf("%q belongs to no part", ch.what)
		}
	}
	for name, base := range builtinThemes {
		ct := customTheme{base: name, parts: map[string]Color{}}
		if got := fixContrast(ct); !got.equal(ct) {
			t.Errorf("%s as it comes: changed %v", name, got.parts)
		}
		// each part in the color it must stand out from
		for p, col := range map[string]Color{"text": base.KeyBg, "small_text": base.KeyBg, "cursor": base.KeyBg, "icons": base.KeyBg,
			"blink": base.KeyBg, "shadow": base.Bg} {
			ct := customTheme{base: name, parts: map[string]Color{p: col}}
			fixed := fixContrast(ct)
			if w := contrastWarnings(fixed.theme(""), base); len(w) > 0 || unusableTheme(fixed.theme("")) != "" {
				t.Errorf("%s, %s as the keys: still %v %q", name, p, w, unusableTheme(fixed.theme("")))
			}
			if again := fixContrast(fixed); !again.equal(fixed) {
				t.Errorf("%s, %s: a second time changed %v to %v", name, p, fixed.parts, again.parts)
			}
		}
		// Shift in every gray: its text is only black or white
		for l := 0; l <= 100; l += 4 {
			fixed := fixContrast(customTheme{base: name, parts: map[string]Color{"shift_on": fromHSL([3]int{0, 0, l})}})
			if w := contrastWarnings(fixed.theme(""), base); len(w) > 0 {
				t.Errorf("%s, Shift in gray %d: still %v", name, l, w)
			}
		}
		// other backgrounds: what was easy to see stays so, unless the keyboard could not be used otherwise
		for _, bg := range []string{"#ffffff", "#000000", "#a1e8ac", "#18d71e", "#600fa3"} {
			was := customTheme{base: name, parts: map[string]Color{"background": hex(bg)}}
			fixed := fixContrast(was)
			if unusableTheme(was.theme("")) != "" && unusableTheme(fixed.theme("")) == "" {
				continue
			}
			before := contrastWarnings(was.theme(""), base)
			for _, w := range contrastWarnings(fixed.theme(""), base) {
				if !slices.Contains(before, w) {
					t.Errorf("%s on %s: %s got hard to see, %v", name, bg, w, fixed.parts)
				}
			}
		}
	}

	// dark keys on white: the text gives up some contrast on the keys to be seen on both
	white := fixContrast(customTheme{base: "github_dark", parts: map[string]Color{"background": hex("#ffffff")}})
	if why := unusableTheme(white.theme("")); why != "" {
		t.Errorf("github_dark on white: %s %v", why, white.parts)
	}

	// a theme that can be used stays so, with the keys and the background on either side of the text
	for l := 0; l <= 100; l += 2 {
		ct := customTheme{base: "onedark", parts: map[string]Color{"background": hex("#f4f4f4"), "text": fromHSL([3]int{0, 0, l})}}
		if fixed := fixContrast(ct); unusableTheme(ct.theme("")) == "" && unusableTheme(fixed.theme("")) != "" {
			t.Errorf("onedark on white, text %v: now %v, %s", ct.parts["text"], fixed.parts["text"], unusableTheme(fixed.theme("")))
		}
	}

	ct := customTheme{base: "github_dark", parts: map[string]Color{"icons": hex("#204020"), "keys": Themes["github_dark"].KeyBg}}
	fixed := fixContrast(ct)
	if len(fixed.parts) != 2 || fixed.parts["keys"] != ct.parts["keys"] || ct.parts["icons"] != hex("#204020") {
		t.Errorf("from %v to %v: want only the icons changed, in the copy", ct.parts, fixed.parts)
	}
	was, now := toHSL(ct.parts["icons"]), toHSL(fixed.parts["icons"])
	if d := now[0] - was[0]; d > 2 && d < 358 || d < -2 && d > -358 || now[2] <= was[2] || now[1] < was[1]-3 || now[1] > was[1]+3 {
		t.Errorf("icons went from %v to %v, want only lighter", was, now)
	}
	less := fixed.clone()
	less.parts["icons"] = fromHSL([3]int{was[0], was[1], now[2] - 2})
	if w := contrastWarnings(less.theme(""), builtinThemes["github_dark"]); len(w) != 1 {
		t.Errorf("icons 2 darker: %v, want still hard to see", w)
	}

	// the cursor must also stand out from the special keys
	ct = customTheme{base: "github_dark", parts: map[string]Color{"special_keys": Themes["github_dark"].HighlightBg}}
	if got := fixContrast(ct).theme(""); contrastRatio(got.HighlightBg, got.ModifierBg) < minThemeCursor {
		t.Errorf("special keys in the cursor's color: still too close, %v on %v", got.HighlightBg, got.ModifierBg)
	}
}

func TestFixContrastRow(t *testing.T) {
	s, _ := colorsState(t)
	text := func() string {
		focusRow(t, s, "fix_contrast")
		return valueText(s.focused(), &s.cfg)
	}
	s.cfg.Theme.Name = "github_dark"
	press(t, s, "fix_contrast", settingsInput{ctl: ctlConfirm})
	if got := text(); got != "Built In" || s.cfg.Theme.Name != "github_dark" || s.colors.changed() {
		t.Errorf("a built-in theme: %q, theme %q", got, s.cfg.Theme.Name)
	}
	s.colors.part = themePartIndex("text")
	s.colors.setColor(&s.cfg, Themes["github_dark"].KeyBg)
	if got := text(); got != "" {
		t.Errorf("text in the keys' color: %q", got)
	}
	press(t, s, "fix_contrast", settingsInput{ctl: ctlConfirm})
	if w, got := s.colors.warning(&s.cfg), text(); w != "" || got != "Nothing to Fix" {
		t.Errorf("fixed: warning %q, row %q", w, got)
	}
	if got := s.colors.sliders(&s.cfg); got != toHSL(Themes["custom_1"].KeyText) {
		t.Errorf("the sliders show %v, the text is %v", got, toHSL(Themes["custom_1"].KeyText))
	}
	// black keys on a white background: no text color is good on both
	for p, col := range map[string]Color{"keys": c(0, 0, 0), "special_keys": c(0, 0, 0), "background": c(255, 255, 255)} {
		s.colors.part = themePartIndex(p)
		s.colors.setColor(&s.cfg, col)
	}
	press(t, s, "fix_contrast", settingsInput{ctl: ctlConfirm})
	if w, got := s.colors.warning(&s.cfg), text(); w == "" || got != "Change the Keys or Background" {
		t.Errorf("black on white: warning %q, row %q", w, got)
	}
}

// Slots: a new theme takes the picked or the first free one, never one whose file could not be read
func TestThemeSlots(t *testing.T) {
	s, _ := colorsState(t)
	dir := t.TempDir()
	writeThemes(t, dir, map[string]string{"custom_1.theme": "base = nord\n", "custom_2.theme": "broken\n", "mine.theme": "base = dracula\n"})
	loadCustomThemes(dir)
	s.colors.markSaved()
	slot := func() string {
		focusRow(t, s, "slot")
		return valueText(s.focused(), &s.cfg)
	}
	want := func(when, theme, text string) {
		t.Helper()
		if got := slot(); s.cfg.Theme.Name != theme || got != text {
			t.Errorf("%s: theme %q, slot %q, want %q, %q", when, s.cfg.Theme.Name, got, theme, text)
		}
	}
	s.cfg.Theme.Name = "gold"
	want("a built-in theme", "gold", "3 of 5 (Empty)")
	press(t, s, "slot", settingsInput{dx: -1}) // over the broken 2
	want("left", "custom_1", "1 of 5")
	press(t, s, "slot", settingsInput{dx: -1})
	want("left again, back on the first theme", "gold", "5 of 5 (Empty)")
	s.colors.from = ""
	s.cfg.Theme.Name = "custom_1"
	press(t, s, "slot", settingsInput{dx: -1})
	want("left from a custom theme", "nord", "5 of 5 (Empty)")
	press(t, s, "slot", settingsInput{dx: -1})
	press(t, s, "lightness", settingsInput{dx: 1})
	want("a change", "custom_4", "4 of 5")
	if customThemes["custom_4"].base != "nord" || len(customThemes["custom_1"].parts) != 0 {
		t.Errorf("custom themes %v", customThemes)
	}
	s.cfg.Theme.Name = "mine"
	want("a theme with its own name", "mine", "None")
	press(t, s, "slot", settingsInput{dx: 1})
	want("right from it", "custom_1", "1 of 5")
	if got := slotText("2"); got != "2 of 5 (Broken File)" {
		t.Errorf("a broken file: %q", got)
	}

	// 3 and 5 filled too: no room
	for i, n := range []string{"gold", "candy"} {
		s.cfg.Theme.Name = n
		press(t, s, "lightness", settingsInput{dx: 1})
		if i == 0 { // 5 is still free
			press(t, s, "slot", settingsInput{dx: -1})
			want("left over the broken 2", "custom_1", "1 of 5")
		}
	}
	want("the last one", "custom_5", "5 of 5")
	if names := []string{"custom_1", "custom_3", "custom_4", "custom_5", "mine"}; !slices.Equal(themeOrder[:5], names) {
		t.Errorf("the list starts %v, want %v", themeOrder[:5], names)
	}
	s.colors.slot = 4 // picked while empty, then its theme came back with Use File
	if n := s.colors.newSlot(); n != 0 {
		t.Errorf("a new theme would replace the one in slot %d", n)
	}
	s.colors.slot = 0
	s.cfg.Theme.Name = "gold"
	want("full", "gold", "None")
	if w := s.colors.warning(&s.cfg); w != "No free slot. Delete a theme or fix the broken file." {
		t.Errorf("full, with a broken file: warning %q", w)
	}
	delete(badThemeFiles, "custom_2")
	setCustomTheme("custom_2", customTheme{base: "nord", parts: map[string]Color{}})
	if w := s.colors.warning(&s.cfg); w != "All 5 custom slots are used. Delete a theme first." {
		t.Errorf("full: warning %q", w)
	}
	before, hsl := len(customThemes), s.colors.sliders(&s.cfg)
	press(t, s, "lightness", settingsInput{dx: 1})
	if s.cfg.Theme.Name != "gold" || len(customThemes) != before || s.colors.sliders(&s.cfg) != hsl {
		t.Errorf("full: a change made %q, %d themes, sliders %v", s.cfg.Theme.Name, len(customThemes), s.colors.sliders(&s.cfg))
	}
	s.cfg.Theme.Name = "custom_3"
	if w := s.colors.warning(&s.cfg); strings.Contains(w, "slots") {
		t.Errorf("full, on a custom theme: %q", w)
	}
	press(t, s, "lightness", settingsInput{dx: 1})
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	want("after Delete Theme", "gold", "3 of 5 (Empty)")
}

// The Theme rows say which theme a custom one came from
func TestThemeChoiceNamesBase(t *testing.T) {
	s, _ := colorsState(t)
	s.cfg.Theme.Name = "rose_pine"
	press(t, s, "lightness", settingsInput{dx: 1})
	for _, page := range []int{pageLook, pageColors} {
		s.page = page
		focusRow(t, s, "theme")
		if got := valueText(s.focused(), &s.cfg); got != "Custom 1 (from Rose Pine)" {
			t.Errorf("page %d: %q", page, got)
		}
	}
}

// A theme file nobody could read is reported, and the settings window does not wear it
func TestUnreadableThemeFile(t *testing.T) {
	noCustomThemes(t)
	dir := t.TempDir()
	writeThemes(t, dir, map[string]string{"bad.theme": "base = nord\ntext = #3b4252\nkeys = #3b4252\n", "good.theme": "base = nord\nkeys = #203040\n"})
	notes := loadCustomThemes(dir)
	if len(notes) != 1 || !strings.Contains(notes[0], "bad.theme is hard to use: The text is too close") {
		t.Errorf("notes %q", notes)
	}
	if got := windowTheme(Themes["bad"]); got != builtinThemes[DefaultConfig().Theme.Name] {
		t.Errorf("the window wears %q", got.Name)
	}
	if got := windowTheme(Themes["good"]); got != Themes["good"] {
		t.Errorf("a readable theme: the window wears %q", got.Name)
	}
	if _, ok := customThemes["bad"]; !ok || badThemeFiles["bad"] {
		t.Error("the theme is not in the list any more")
	}
}

func TestColorsPageTexts(t *testing.T) {
	s, _ := colorsState(t)
	for i := range themeParts {
		s.colors.part = i
		for _, r := range s.pageRows() {
			if rowLabels[r.key] == "" {
				t.Errorf("%s: no label", r.key)
			}
			if v := valueText(r, &s.cfg); v == "" || strings.Contains(v, "_") || v == "?" {
				t.Errorf("%s: value %q", r.key, v)
			}
			if r.swatch != nil && r.swatch(&s.cfg) != themeParts[i].get(GetTheme(s.cfg.Theme.Name)) {
				t.Errorf("%s: wrong swatch", themeParts[i].key)
			}
		}
		key := themeParts[i].key
		if want := key == "shift_on" || key == "blink"; (s.editedPart() == key) != want {
			t.Errorf("%s: preview shows %q", key, s.editedPart())
		}
	}
	s.page = pageLook
	if s.editedPart() != "" {
		t.Error("the Look page's preview shows a part in use")
	}
	if n := len(s.colors.rows()); n > settingsMaxRows {
		t.Errorf("%d rows, the layout draws %d", n, settingsMaxRows)
	}
}

// Revert on Colors drops the edits and brings a deleted theme back; on Look
// it leaves the edits alone
func TestRevertColors(t *testing.T) {
	s, st := colorsState(t)
	press(t, s, "lightness", settingsInput{dx: 1})
	if !s.save() {
		t.Fatal("not saved")
	}
	saved := customThemes["custom_1"].clone()
	st.log = nil
	press(t, s, "lightness", settingsInput{dx: 1})
	s.page = pageLook
	if s.pageChanged() {
		t.Error("a color edit counts as a change on Look")
	}
	s.page = pageColors
	yes := func() {
		s.apply(settingsInput{ctl: ctlRevert})
		s.apply(settingsInput{ctl: ctlConfirm})
	}
	yes()
	if s.changed() || !customThemes["custom_1"].equal(saved) {
		t.Errorf("edit: changed %v, theme %v", s.changed(), customThemes["custom_1"])
	}
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	yes()
	if s.changed() || s.cfg.Theme.Name != "custom_1" || !slices.Contains(themeOrder, "custom_1") {
		t.Errorf("deletion: changed %v, theme %q, order has it %v", s.changed(), s.cfg.Theme.Name, slices.Contains(themeOrder, "custom_1"))
	}
	// a deleted theme the config does not name comes back too
	s.cfg.Theme.Name = "dark"
	if !s.save() {
		t.Fatal("not saved")
	}
	s.cfg.Theme.Name = "custom_1"
	press(t, s, "delete_theme", settingsInput{ctl: ctlConfirm})
	yes()
	if s.changed() || s.cfg.Theme.Name != "dark" || !slices.Contains(themeOrder, "custom_1") {
		t.Errorf("deletion of another theme: changed %v, theme %q, order has it %v", s.changed(), s.cfg.Theme.Name, slices.Contains(themeOrder, "custom_1"))
	}
	st.log = nil
	press(t, s, "slot", settingsInput{dx: 1})
	press(t, s, "slot", settingsInput{dx: 1})
	press(t, s, "lightness", settingsInput{dx: 1}) // a new theme, never saved
	yes()
	if _, ok := Themes["custom_2"]; ok || s.changed() || s.cfg.Theme.Name != "dark" {
		t.Errorf("new theme: still there %v, changed %v, theme %q", ok, s.changed(), s.cfg.Theme.Name)
	}
	if len(st.log) != 0 {
		t.Errorf("Revert wrote %v", st.log)
	}
}
