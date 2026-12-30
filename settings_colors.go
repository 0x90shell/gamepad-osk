package main

// The Colors page: it edits the selected theme part by part. A built-in theme
// stays as it is: its first change makes a custom theme. Edits show at once
// and reach the theme files with Save.

import (
	"cmp"
	"errors"
	"fmt"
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
	slot  int                    // the empty slot picked for the next new theme, 0 for the first free one
	from  string                 // the built-in theme shown before Custom Slot went to a custom one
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

// themeSlots is how many themes the window makes: custom_1 and up. Files added by hand under other names do not count.
const themeSlots = 5

const builtInText = "Built In" // an action a built-in theme does not have

func slotName(n int) string { return "custom_" + strconv.Itoa(n) }

// slotFree is whether slot n can take a new theme: no theme here has it, nor a file that could not be read
func slotFree(n int) bool {
	_, used := customThemes[slotName(n)]
	return !used && !badThemeFiles[slotName(n)]
}

// newSlot is the slot a new theme goes to: the one picked, else the first free one, 0 for none
func (e *themeEditor) newSlot() int {
	if e.slot > 0 && slotFree(e.slot) {
		return e.slot
	}
	for n := 1; n <= themeSlots; n++ {
		if slotFree(n) {
			return n
		}
	}
	return 0
}

// slotValue is the slot of the theme, or of the one a change to a built-in theme makes, "" for none
func (e *themeEditor) slotValue(c *Config) string {
	n := 0
	if _, own := customThemes[c.Theme.Name]; !own {
		n = e.newSlot()
	} else {
		for i := 1; i <= themeSlots; i++ {
			if c.Theme.Name == slotName(i) {
				n = i
			}
		}
	}
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// setSlot selects the slot's theme. An empty slot is kept for the next new theme, and a custom theme gives
// way to the built-in one shown before it, else its base, so the next change makes one there. A slot with a
// broken file is not taken.
func (e *themeEditor) setSlot(c *Config, n int) {
	ct, own := customThemes[c.Theme.Name]
	if _, used := customThemes[slotName(n)]; used {
		if !own {
			e.from = GetTheme(c.Theme.Name).Name
		}
		c.Theme.Name = slotName(n)
		return
	}
	if !slotFree(n) {
		return
	}
	e.slot = n
	if own {
		c.Theme.Name = cmp.Or(e.from, ct.base)
	}
}

func (e *themeEditor) slotRow() settingsRow {
	slots := make([]string, themeSlots)
	for i := range slots {
		slots[i] = strconv.Itoa(i + 1)
	}
	choices := func(c *Config) []string { return withCurrent(slots, e.slotValue(c)) }
	return settingsRow{key: "slot", page: pageColors, kind: rowChoice, choices: choices,
		get: func(c *Config) int { return slices.Index(choices(c), e.slotValue(c)) },
		set: func(c *Config, v int) {
			if v < themeSlots {
				e.setSlot(c, v+1)
			}
		}}
}

// full is whether a change to this theme would need a new one and there is no room for it
func (e *themeEditor) full(c *Config) bool {
	_, own := customThemes[c.Theme.Name]
	return !own && e.newSlot() == 0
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
	if hsl[i] == v || e.full(c) {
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
		name = slotName(e.newSlot())
		e.slot = 0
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

// fixContrast makes what the warning names easier to see
func (e *themeEditor) fixContrast(c *Config) {
	if ct, ok := customThemes[c.Theme.Name]; ok {
		setCustomTheme(c.Theme.Name, fixContrast(ct))
	}
}

func (e *themeEditor) fixText(c *Config) string {
	ct, ok := customThemes[c.Theme.Name]
	switch {
	case !ok:
		return builtInText
	case !fixContrast(ct).equal(ct):
		return ""
	case e.warning(c) != "":
		return "Change the Keys or Background"
	}
	return "Nothing to Fix"
}

// deleteTheme takes the custom theme off the list and selects its base. One with a file stays in Themes
// until Save: the config file may still name it.
func (e *themeEditor) deleteTheme(c *Config) {
	if ct, ok := customThemes[c.Theme.Name]; ok {
		delete(customThemes, c.Theme.Name)
		if _, onDisk := e.saved[c.Theme.Name]; !onDisk {
			delete(Themes, c.Theme.Name)
		}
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

// undoAll drops every unsaved edit, new theme and deletion
func (e *themeEditor) undoAll() {
	for _, name := range append(e.edited(), e.removed()...) {
		e.undo(name)
	}
	e.slot, e.from = 0, ""
}

// unusable says which edited or newly picked theme nobody could type with, "" for none. A theme the config
// already names does not stop the other settings from being saved.
func (e *themeEditor) unusable(orig, cfg *Config) string {
	names := e.edited()
	if cfg.Theme.Name != orig.Theme.Name {
		names = append(names, cfg.Theme.Name)
	}
	for _, name := range names {
		if why := unusableTheme(GetTheme(name)); why != "" {
			return themeTitle(name) + ": " + why
		}
	}
	return ""
}

// warning is the help line on this page when there is one: that there is no room for a new theme, why nobody could type with this one,
// else what is hard to see in it, "" for nothing
func (e *themeEditor) warning(c *Config) string {
	ct, ok := customThemes[c.Theme.Name]
	if !ok {
		if e.full(c) {
			for n := 1; n <= themeSlots; n++ {
				if badThemeFiles[slotName(n)] {
					return "No free slot. Delete a theme or fix the broken file."
				}
			}
			return fmt.Sprintf("All %d custom slots are used. Delete a theme first.", themeSlots)
		}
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
		e.slotRow(),
		{key: "part", page: pageColors, kind: rowChoice, choices: fixed(partKeys()),
			get:    func(*Config) int { return e.part },
			set:    func(_ *Config, v int) { e.part = v },
			swatch: func(c *Config) Color { return themeParts[e.part].get(GetTheme(c.Theme.Name)) },
			open:   (*settingsState).openList,
			marks:  func(c *Config, v int) []Color { return []Color{themeParts[v].get(GetTheme(c.Theme.Name))} }},
		{key: "pick_color", page: pageColors, kind: rowAction, open: (*settingsState).openGrid,
			text: func(c *Config) string { return hexColor(themeParts[e.part].get(GetTheme(c.Theme.Name))) }},
		slider("hue", 0, 359),
		slider("saturation", 1, 100),
		slider("lightness", 2, 100),
		{key: "fix_contrast", page: pageColors, kind: rowAction, run: e.fixContrast, text: e.fixText},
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
				return builtInText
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
		s.colors.saved[name] = customThemes[name] // also when the config fails after this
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
