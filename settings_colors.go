package main

// The Colors page: it edits the selected theme part by part. A built-in theme
// stays as it is: its first change makes a custom theme. Edits show at once
// and reach the theme files with Save.

import (
	"errors"
	"io/fs"
	"log"
	"maps"
	"slices"
	"strconv"
)

type themeEditor struct {
	saved map[string]customTheme // the custom themes as the files have them
	part  int                    // the chosen one of themeParts
	hsl   [3]int                 // the sliders. A gray has no hue, so they are not read back from the color
	color Color                  // what hsl stands for
}

func newThemeEditor() *themeEditor {
	e := &themeEditor{}
	e.markSaved()
	return e
}

func (e *themeEditor) markSaved() {
	e.saved = maps.Clone(customThemes) // an edit replaces a theme, it never changes one in place
}

// edited are the themes Save writes, removed those whose files it deletes
func (e *themeEditor) edited() []string {
	var out []string
	for name, ct := range customThemes {
		if old, ok := e.saved[name]; !ok || !ct.equal(old) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (e *themeEditor) removed() []string {
	var out []string
	for name := range e.saved {
		if _, ok := customThemes[name]; !ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (e *themeEditor) changed() bool { return len(e.edited())+len(e.removed()) > 0 }

// savedTheme is a theme without the edits since the last Save
func (e *themeEditor) savedTheme(name string) Theme {
	if ct, ok := e.saved[name]; ok {
		return ct.theme(name)
	}
	return GetTheme(name)
}

// newName is the first free custom_N
func (e *themeEditor) newName() string {
	for n := 1; ; n++ {
		name := "custom_" + strconv.Itoa(n)
		_, used := customThemes[name]
		_, onDisk := e.saved[name]
		if !used && !onDisk && !badThemeFiles[name] {
			return name
		}
	}
}

// sliders are the hue, saturation and lightness of the chosen part
func (e *themeEditor) sliders(c *Config) [3]int {
	if col := themeParts[e.part].get(GetTheme(c.Theme.Name)); col != e.color {
		e.color, e.hsl = col, toHSL(col)
	}
	return e.hsl
}

func (e *themeEditor) setSlider(c *Config, i, v int) {
	hsl := e.sliders(c)
	if hsl[i] == v {
		return
	}
	hsl[i] = v
	e.hsl = hsl
	if col := fromHSL(hsl); col != e.color {
		e.color = col
		e.setColor(c, col)
	}
}

func (e *themeEditor) setColor(c *Config, col Color) {
	name := c.Theme.Name
	ct, ok := customThemes[name]
	if !ok {
		ct = customTheme{base: GetTheme(name).Name, parts: map[string]Color{}}
		name = e.newName()
	}
	ct = ct.clone()
	ct.parts[themeParts[e.part].key] = col
	setCustomTheme(name, ct)
	sortThemes()
	c.Theme.Name = name
}

// partChanged is whether the chosen part has its own color in a custom theme
func (e *themeEditor) partChanged(c *Config) bool {
	_, ok := customThemes[c.Theme.Name].parts[themeParts[e.part].key]
	return ok
}

// resetPart gives the chosen part the base theme's color again
func (e *themeEditor) resetPart(c *Config) {
	if e.partChanged(c) {
		ct := customThemes[c.Theme.Name].clone()
		delete(ct.parts, themeParts[e.part].key)
		setCustomTheme(c.Theme.Name, ct)
	}
}

// deleteTheme takes the custom theme off the list and selects its base. It stays in Themes until
// Save: the config file still names it.
func (e *themeEditor) deleteTheme(c *Config) {
	if ct, ok := customThemes[c.Theme.Name]; ok {
		delete(customThemes, c.Theme.Name)
		sortThemes()
		c.Theme.Name = ct.base
	}
}

// keep brings back a deleted theme that a config from the file uses
func (e *themeEditor) keep(name string) {
	if ct, ok := e.saved[name]; ok && !slices.Contains(themeOrder, name) {
		setCustomTheme(name, ct)
		sortThemes()
	}
}

// undo drops the unsaved edits of a theme; a new one is gone
func (e *themeEditor) undo(name string) {
	if ct, ok := e.saved[name]; ok {
		setCustomTheme(name, ct)
	} else if _, ok := customThemes[name]; ok {
		delete(customThemes, name)
		delete(Themes, name)
	}
	sortThemes()
}

// unusable says which edited theme nobody could type with, "" for none
func (e *themeEditor) unusable() string {
	for _, name := range e.edited() {
		if why := unusableTheme(Themes[name]); why != "" {
			return themeTitle(name) + ": " + why
		}
	}
	return ""
}

// warning is the line under the rows: why Save would refuse the theme, else what is hard to see in it, "" for nothing
func (e *themeEditor) warning(c *Config) string {
	ct, ok := customThemes[c.Theme.Name]
	if !ok {
		return ""
	}
	if why := unusableTheme(Themes[c.Theme.Name]); why != "" {
		return why
	}
	low := contrastWarnings(Themes[c.Theme.Name], builtinThemes[ct.base])
	switch len(low) {
	case 0:
		return ""
	case 1:
		return "Hard to see: " + low[0] + "."
	}
	return "Hard to see: " + low[0] + " and " + strconv.Itoa(len(low)-1) + " more."
}

func partKeys() []string {
	keys := make([]string, 0, len(themeParts))
	for _, p := range themeParts {
		keys = append(keys, p.key)
	}
	return keys
}

// rows are the page's rows
func (e *themeEditor) rows() []settingsRow {
	slider := func(key string, i, hi int) settingsRow {
		return settingsRow{key: key, page: pageColors, kind: rowSlider, max: hi, step: 5,
			get: func(c *Config) int { return e.sliders(c)[i] },
			set: func(c *Config, v int) { e.setSlider(c, i, v) }}
	}
	return []settingsRow{
		themeRow(pageColors),
		{key: "part", page: pageColors, kind: rowChoice, choices: fixed(partKeys()),
			get:    func(*Config) int { return e.part },
			set:    func(_ *Config, v int) { e.part = v },
			swatch: func(c *Config) Color { return themeParts[e.part].get(GetTheme(c.Theme.Name)) }},
		slider("hue", 0, 359),
		slider("saturation", 1, 100),
		slider("lightness", 2, 100),
		{key: "reset_part", page: pageColors, kind: rowAction, run: e.resetPart,
			text: func(c *Config) string {
				if e.partChanged(c) {
					return ""
				}
				return "Not Changed"
			}},
		{key: "delete_theme", page: pageColors, kind: rowAction, run: e.deleteTheme,
			text: func(c *Config) string {
				if _, ok := customThemes[c.Theme.Name]; ok {
					return ""
				}
				return "Built In"
			}},
	}
}

// themeConflict is a theme changed both here and in its file since the window read it
type themeConflict struct {
	name string
	base string      // the theme it starts from here
	ct   customTheme // what the file has now
	err  error       // why it has no theme: the file is gone or broken
}

func (s *settingsState) themeConflicts() []themeConflict {
	var out []themeConflict
	for _, name := range append(s.colors.edited(), s.colors.removed()...) {
		ct, err := s.store.readTheme(name)
		same := func(themes map[string]customTheme) bool {
			t, ok := themes[name]
			if errors.Is(err, fs.ErrNotExist) {
				return !ok
			}
			return err == nil && ok && t.equal(ct)
		}
		if !same(s.colors.saved) && !same(customThemes) {
			mine, ok := customThemes[name]
			if !ok {
				mine = s.colors.saved[name]
			}
			out = append(out, themeConflict{name, mine.base, ct, err})
		}
	}
	return out
}

// takeFile puts the file's version of a theme in place of the one here. A config that uses a theme
// whose file is gone or broken gets its base.
func (e *themeEditor) takeFile(c themeConflict, cfg *Config) {
	if c.err == nil {
		e.saved[c.name] = c.ct
		setCustomTheme(c.name, c.ct)
	} else {
		if cfg.Theme.Name == c.name {
			cfg.Theme.Name = c.base
		}
		delete(e.saved, c.name)
		delete(customThemes, c.name)
		delete(Themes, c.name)
		badThemeFiles[c.name] = !errors.Is(c.err, fs.ErrNotExist)
	}
	sortThemes()
}

// saveThemes writes the edited theme files. The deleted ones go after the config, which may still name one.
func (s *settingsState) saveThemes() error {
	for _, name := range s.colors.edited() {
		if err := s.store.writeTheme(name, customThemes[name]); err != nil {
			return err
		}
	}
	return nil
}

// deleteThemes removes the files of deleted themes. reset has brought back one the config still names.
func (s *settingsState) deleteThemes() error {
	var failed error
	for _, name := range s.colors.removed() {
		if err := s.store.removeTheme(name); err != nil {
			log.Printf("Warning: cannot delete theme %s: %v", name, err)
			failed = err
			setCustomTheme(name, s.colors.saved[name])
			sortThemes()
			continue
		}
		delete(Themes, name)
	}
	return failed
}

// editedPart is the theme part the preview must show in use: Shift on or the blink.
// The others are always in the picture.
func (s *settingsState) editedPart() string {
	if key := themeParts[s.colors.part].key; s.page == pageColors && (key == "shift_on" || key == "blink") {
		return key
	}
	return ""
}
