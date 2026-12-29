package main

// Settings window model: the rows, what each one changes in a Config, and
// the keys Save writes. No drawing here.

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

type rowKind int

const (
	rowChoice rowKind = iota
	rowToggle
	rowSlider
	rowAction // no value: confirm runs it
)

// Settings pages: the look, the theme's colors, the pad and keys, the mouse, the
// button mapping, the pad test (no rows)
const (
	pageLook = iota
	pageColors
	pagePad
	pageMouse
	pageButtons
	pageTest
)

type settingsRow struct {
	key  string // text key and config key
	page int
	kind rowKind
	// choice: the config values to pick from, the current one included
	choices func(c *Config) []string
	// choice: index into choices; toggle: 0 or 1; slider: the value
	get func(c *Config) int
	set func(c *Config, v int)
	// slider range and step
	min, max, step int
	run            func(c *Config)        // action: what confirm does
	text           func(c *Config) string // action: a word where the others show a value
	swatch         func(c *Config) Color  // a color shown by the value, or nil

	open  func(s *settingsState, r settingsRow) // confirm opens a popup, or nil
	marks func(c *Config, v int) []Color        // the colors beside a choice in its list, or nil
}

func (r settingsRow) swatches(c *Config, v int) []Color {
	if r.marks == nil {
		return nil
	}
	return r.marks(c, v)
}

// comboChoices: show/hide combos to pick from, empty = off
var comboChoices = []string{"", "select+start", "guide+start", "guide+select", "l3+r3"}

var keyHintChoices = []string{"pad", "pad_color", "generic", "text", "off"}

var controllerChoices = []string{ProfileAuto, ProfileXbox, ProfileXbox360, ProfilePlayStation,
	ProfilePS4, ProfilePS3, ProfileNintendo, Profile8BitDo, ProfileGeneric}

// mouseChoices: the mouse row sets [mouse] enabled and mouse_stick
var mouseChoices = []string{"off", "right", "left"}

// mappingButtons: buttons an action can take. l3 and r3 belong to Caps Lock and left click.
var mappingButtons = []string{"a", "b", "x", "y", "lb", "rb", "lt", "rt", "start", "select"}

type buttonAction struct {
	key      string
	field    func(*ButtonsConfig) *string
	optional bool // can be off (empty)
}

var buttonActions = []buttonAction{
	{"press", func(b *ButtonsConfig) *string { return &b.Press }, false},
	{"close", func(b *ButtonsConfig) *string { return &b.Close }, false},
	{"backspace", func(b *ButtonsConfig) *string { return &b.Backspace }, false},
	{"space", func(b *ButtonsConfig) *string { return &b.Space }, false},
	{"shift", func(b *ButtonsConfig) *string { return &b.Shift }, false},
	{"enter", func(b *ButtonsConfig) *string { return &b.Enter }, false},
	{"left_click", func(b *ButtonsConfig) *string { return &b.LeftClick }, false},
	{"right_click", func(b *ButtonsConfig) *string { return &b.RightClick }, false},
	{"position_toggle", func(b *ButtonsConfig) *string { return &b.PositionToggle }, true},
}

// withCurrent keeps a value set by hand in the file among the choices
func withCurrent(list []string, cur string) []string {
	if slices.Contains(list, cur) {
		return list
	}
	return append(slices.Clone(list), cur)
}

// choiceRow: orig is the config the window opened with, so a value set by
// hand there can be picked again after stepping off it
func choiceRow(orig *Config, key string, page int, list func(c *Config) []string, field func(c *Config) *string) settingsRow {
	choices := func(c *Config) []string { return withCurrent(withCurrent(list(c), *field(orig)), *field(c)) }
	return settingsRow{key: key, page: page, kind: rowChoice, choices: choices,
		get: func(c *Config) int { return slices.Index(choices(c), *field(c)) },
		set: func(c *Config, v int) { *field(c) = choices(c)[v] },
	}
}

func fixed(list []string) func(*Config) []string { return func(*Config) []string { return list } }

func toggleRow(key string, page int, field func(c *Config) *bool) settingsRow {
	return settingsRow{key: key, page: page, kind: rowToggle,
		get: func(c *Config) int { return b2i(*field(c)) },
		set: func(c *Config, v int) { *field(c) = v != 0 },
	}
}

// sliderRow takes its range from the config rule for key
func sliderRow(key string, page, step int, field func(c *Config) *int) settingsRow {
	lo, hi := ruleRange(key)
	return settingsRow{key: key, page: page, kind: rowSlider, min: int(lo), max: int(hi), step: step,
		get: func(c *Config) int { return *field(c) },
		set: func(c *Config, v int) { *field(c) = v },
	}
}

// floatSliderRow is a slider over a number with two decimals, in hundredths
func floatSliderRow(key string, page, step int, field func(c *Config) *float64) settingsRow {
	lo, hi := ruleRange(key)
	return settingsRow{key: key, page: page, kind: rowSlider,
		min: int(math.Round(lo * 100)), max: int(math.Round(hi * 100)), step: step,
		get: func(c *Config) int { return int(math.Round(*field(c) * 100)) },
		set: func(c *Config, v int) { *field(c) = float64(v) / 100 },
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func mouseValue(c *Config) string {
	if !c.Mouse.Enabled {
		return "off"
	}
	if c.Gamepad.MouseStick == "left" {
		return "left"
	}
	return "right"
}

// mappingRow puts one action on a button. A button another action has is
// swapped: that action takes this one's old button (assignButton).
func mappingRow(orig *Config, a buttonAction) settingsRow {
	choices := mappingButtons
	if a.optional {
		choices = append([]string{""}, mappingButtons...)
	}
	r := choiceRow(orig, a.key, pageButtons, fixed(choices), func(c *Config) *string { return a.field(&c.Gamepad.Buttons) })
	r.set = func(c *Config, v int) { assignButton(&c.Gamepad.Buttons, a.key, r.choices(c)[v]) }
	return r
}

// themeRow picks a theme. A name that is no theme, or a deleted one, cannot be picked again.
func themeRow(page int) settingsRow {
	choices := func(c *Config) []string { return withCurrent(themeOrder, c.Theme.Name) }
	return settingsRow{key: "theme", page: page, kind: rowChoice, choices: choices,
		get:  func(c *Config) int { return slices.Index(choices(c), c.Theme.Name) },
		set:  func(c *Config, v int) { c.Theme.Name = choices(c)[v] },
		open: (*settingsState).openList,
		marks: func(c *Config, v int) []Color {
			return notableColors(GetTheme(choices(c)[v]))
		},
	}
}

// marginMax is the slider's end: the config allows more, for unusual setups
const marginMax = 200

// marginRow's slider reaches past marginMax only to a larger value set by hand
func marginRow(orig *Config) settingsRow {
	r := sliderRow("margin", pageLook, 10, func(c *Config) *int { return &c.Window.Margin })
	r.max = max(marginMax, orig.Window.Margin)
	return r
}

// settingsRows lists every row but the Colors page's (themeEditor.rows), in page order, for a window opened on orig
func settingsRows(orig Config) []settingsRow {
	o := &orig
	rows := []settingsRow{
		themeRow(pageLook),
		choiceRow(o, "key_style", pageLook, fixed([]string{"square", "rounded"}),
			func(c *Config) *string { return &c.Theme.KeyStyle }),
		toggleRow("key_shadow", pageLook, func(c *Config) *bool { return &c.Theme.KeyShadow }),
		floatSliderRow("opacity", pageLook, 5, func(c *Config) *float64 { return &c.Window.Opacity }),
		sliderRow("scale", pageLook, 5, func(c *Config) *int { return &c.Keys.Scale }),
		choiceRow(o, "position", pageLook, fixed([]string{"bottom", "top"}),
			func(c *Config) *string { return &c.Window.Position }),
		marginRow(o),
		choiceRow(o, "key_hints", pageLook, fixed(keyHintChoices),
			func(c *Config) *string { return &c.Theme.KeyHints }),
		toggleRow("legend", pageLook, func(c *Config) *bool { return &c.Theme.Legend }),
		choiceRow(o, "layout", pageLook, fixed(layoutNames),
			func(c *Config) *string { return &c.Keys.Layout }),
		sliderRow("padding", pageLook, 1, func(c *Config) *int { return &c.Keys.Padding }),
		choiceRow(o, "controller", pagePad, fixed(controllerChoices),
			func(c *Config) *string { return &c.Gamepad.Controller }),
		{key: "mouse", page: pageMouse, kind: rowChoice, choices: fixed(mouseChoices),
			get: func(c *Config) int { return slices.Index(mouseChoices, mouseValue(c)) },
			set: func(c *Config, v int) {
				// off keeps the stick: the nav stick stays where it was
				c.Mouse.Enabled = mouseChoices[v] != "off"
				if c.Mouse.Enabled {
					c.Gamepad.MouseStick = mouseChoices[v]
				}
			}},
		sliderRow("sensitivity", pageMouse, 1, func(c *Config) *int { return &c.Mouse.Sensitivity }),
		sliderRow("curve", pageMouse, 10, func(c *Config) *int { return &c.Mouse.Curve }),
		sliderRow("nav_curve", pagePad, 10, func(c *Config) *int { return &c.Gamepad.NavCurve }),
		floatSliderRow("deadzone", pagePad, 5, func(c *Config) *float64 { return &c.Gamepad.Deadzone }),
		sliderRow("long_press_ms", pagePad, 50, func(c *Config) *int { return &c.Gamepad.LongPressMs }),
		sliderRow("mode_hold_ms", pagePad, 250, func(c *Config) *int { return &c.Gamepad.ModeHoldMs }),
		sliderRow("repeat_delay_ms", pagePad, 50, func(c *Config) *int { return &c.Keys.RepeatDelayMs }),
		sliderRow("repeat_rate_ms", pagePad, 10, func(c *Config) *int { return &c.Keys.RepeatRateMs }),
	}
	for _, a := range buttonActions {
		rows = append(rows, mappingRow(o, a))
	}
	// the combo is buttons too
	return append(rows, choiceRow(o, "toggle_combo", pageButtons, fixed(comboChoices),
		func(c *Config) *string { return &c.Gamepad.ToggleCombo }))
}

// changeRowBy is changeRow with another slider step: 1 is the fine step,
// one grid unit (1 %, 1 ms or one hundredth). Other rows ignore it.
func changeRowBy(r settingsRow, c *Config, dir, step int) {
	if r.kind == rowSlider && step > 0 {
		r.step = step
	}
	changeRow(r, c, dir)
}

// changeRow moves a row one step: a choice wraps, a toggle flips, a slider
// stops at its ends. A slider value off the step grid goes to the next grid
// value in that direction. A step that would make a valid config invalid
// (the mouse on with an action on its stick's click) is not taken.
func changeRow(r settingsRow, c *Config, dir int) {
	valid := len(checkConfig(*c)) == 0
	set := r.set
	r.set = func(c *Config, v int) {
		before := *c
		set(c, v)
		if valid && len(checkConfig(*c)) > 0 {
			*c = before
		}
	}
	switch r.kind {
	case rowToggle:
		r.set(c, 1-r.get(c))
	case rowChoice:
		// a choice refused (by assignButton or as invalid) changes nothing: step over it
		was := r.get(c)
		for i := 1; i < len(r.choices(c)) && r.get(c) == was; i++ {
			n := len(r.choices(c))
			r.set(c, ((r.get(c)+i*dir)%n+n)%n)
		}
	case rowSlider:
		v := r.get(c)
		switch {
		case dir > 0:
			v = (v/r.step + 1) * r.step
		case v%r.step != 0:
			v = v / r.step * r.step
		default:
			v -= r.step
		}
		r.set(c, min(r.max, max(r.min, v)))
	case rowAction:
	}
}

// assignButton puts action on button. The action that had button takes
// action's old button; a required action never takes "off", so then nothing
// changes. Returns the action that moved, or "".
func assignButton(b *ButtonsConfig, action, button string) string {
	var self *buttonAction
	for i := range buttonActions {
		if buttonActions[i].key == action {
			self = &buttonActions[i]
		}
	}
	if self == nil || button == "" && !self.optional {
		return ""
	}
	old := *self.field(b)
	moved := ""
	if button != "" {
		for _, other := range buttonActions {
			if other.key == action || *other.field(b) != button {
				continue
			}
			if old == "" && !other.optional {
				return ""
			}
			*other.field(b) = old
			moved = other.key
		}
	}
	*self.field(b) = button
	return moved
}

// configKey is one key the settings window can change, with the text the file holds
type configKey struct {
	section, key string
	value        func(c Config) string
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func buttonKey(a buttonAction) configKey {
	return configKey{"gamepad.buttons", a.key, func(c Config) string { return *a.field(&c.Gamepad.Buttons) }}
}

var settingsKeys = func() []configKey {
	keys := []configKey{
		{"theme", "name", func(c Config) string { return c.Theme.Name }},
		{"theme", "key_style", func(c Config) string { return c.Theme.KeyStyle }},
		{"theme", "key_shadow", func(c Config) string { return strconv.FormatBool(c.Theme.KeyShadow) }},
		{"theme", "key_hints", func(c Config) string { return c.Theme.KeyHints }},
		{"theme", "legend", func(c Config) string { return strconv.FormatBool(c.Theme.Legend) }},
		{"window", "position", func(c Config) string { return c.Window.Position }},
		{"window", "margin", func(c Config) string { return strconv.Itoa(c.Window.Margin) }},
		{"window", "opacity", func(c Config) string { return fmtFloat(c.Window.Opacity) }},
		{"keys", "scale", func(c Config) string { return strconv.Itoa(c.Keys.Scale) }},
		{"keys", "padding", func(c Config) string { return strconv.Itoa(c.Keys.Padding) }},
		{"keys", "layout", func(c Config) string { return c.Keys.Layout }},
		{"keys", "repeat_delay_ms", func(c Config) string { return strconv.Itoa(c.Keys.RepeatDelayMs) }},
		{"keys", "repeat_rate_ms", func(c Config) string { return strconv.Itoa(c.Keys.RepeatRateMs) }},
		{"gamepad", "controller", func(c Config) string { return c.Gamepad.Controller }},
		{"gamepad", "mouse_stick", func(c Config) string { return c.Gamepad.MouseStick }},
		{"gamepad", "nav_curve", func(c Config) string { return strconv.Itoa(c.Gamepad.NavCurve) }},
		{"gamepad", "deadzone", func(c Config) string { return fmtFloat(c.Gamepad.Deadzone) }},
		{"gamepad", "long_press_ms", func(c Config) string { return strconv.Itoa(c.Gamepad.LongPressMs) }},
		{"gamepad", "mode_hold_ms", func(c Config) string { return strconv.Itoa(c.Gamepad.ModeHoldMs) }},
		{"gamepad", "toggle_combo", func(c Config) string { return c.Gamepad.ToggleCombo }},
		{"mouse", "enabled", func(c Config) string { return strconv.FormatBool(c.Mouse.Enabled) }},
		{"mouse", "sensitivity", func(c Config) string { return strconv.Itoa(c.Mouse.Sensitivity) }},
		{"mouse", "curve", func(c Config) string { return strconv.Itoa(c.Mouse.Curve) }},
	}
	for _, a := range buttonActions {
		keys = append(keys, buttonKey(a))
	}
	return keys
}()

type configChange struct{ section, key, value string }

// configChanges lists the keys whose text differs between orig and cfg,
// for Save to write. Unchanged keys are not written.
func configChanges(orig, cfg Config) []configChange {
	var out []configChange
	for _, k := range settingsKeys {
		if v := k.value(cfg); v != k.value(orig) {
			out = append(out, configChange{k.section, k.key, v})
		}
	}
	return out
}

// useFile rebases the window on the file: the original becomes the file, and
// the edit is the file plus the user's changes on the keys that do not
// conflict. A conflict on any button takes the file's whole button set, so a
// swap's two halves move together and no action ends up on two buttons.
// Returns the keys taken from the file, as "section.key".
func useFile(orig, cfg, disk Config, conflicts []configChange) (Config, Config, map[string]bool) {
	take := map[string]bool{}
	for _, ch := range conflicts {
		take[ch.section+"."+ch.key] = true
		if ch.section == "gamepad.buttons" {
			for _, k := range settingsKeys {
				if k.section == ch.section {
					take[k.section+"."+k.key] = true
				}
			}
		}
	}
	var b strings.Builder
	for _, ch := range configChanges(orig, cfg) {
		if !take[ch.section+"."+ch.key] {
			b.WriteString("[" + ch.section + "]\n" + ch.key + " = " + ch.value + "\n")
		}
	}
	mine := disk
	_, _ = parseINIKeys(strings.NewReader(b.String()), &mine) // values from a parsed config: they parse
	return disk, mine, take
}

type saveKind int

const (
	saveNothing  saveKind = iota // no changes: nothing to write
	saveConflict                 // the file changed a key the user changed too: ask
	saveWrite
)

// saveStep is what a Save does with the file as it is now (disk)
type saveStep struct {
	kind      saveKind
	changes   []configChange // the keys to write
	conflicts []configChange // with the file's values
}

func planSave(orig, disk, cfg Config) saveStep {
	changes := configChanges(orig, cfg)
	if len(changes) == 0 {
		return saveStep{kind: saveNothing}
	}
	if c := fileChanges(orig, disk, cfg); len(c) > 0 {
		return saveStep{kind: saveConflict, changes: changes, conflicts: c}
	}
	return saveStep{kind: saveWrite, changes: changes}
}

// fileChanges lists the keys Save would write that were changed in the file
// since the window read it (by hand, or by the keyboard), with the file's value.
// A key changed to the value Save writes is no conflict. orig and disk must be
// read the same way (the file, validated, no command-line options), or every
// value a check fixed shows as a conflict.
func fileChanges(orig, disk, cfg Config) []configChange {
	var out []configChange
	for _, k := range settingsKeys {
		mine, was, now := k.value(cfg), k.value(orig), k.value(disk)
		if mine != was && now != was && now != mine {
			out = append(out, configChange{k.section, k.key, now})
		}
	}
	return out
}
