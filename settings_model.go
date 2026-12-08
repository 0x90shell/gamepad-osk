package main

// Settings window model: the rows, what each one changes in a Config, and
// the keys Save writes. No drawing here.

import (
	"math"
	"slices"
	"strconv"
)

type rowKind int

const (
	rowChoice rowKind = iota
	rowToggle
	rowSlider
)

// Settings pages: the main settings and the button mapping
const (
	pageSettings = iota
	pageButtons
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
}

// comboChoices: show/hide combos to pick from, empty = off
var comboChoices = []string{"", "select+start", "guide+start", "guide+select", "l3+r3"}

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

func toggleRow(key string, field func(c *Config) *bool) settingsRow {
	return settingsRow{key: key, page: pageSettings, kind: rowToggle,
		get: func(c *Config) int { return b2i(*field(c)) },
		set: func(c *Config, v int) { *field(c) = v != 0 },
	}
}

func sliderRow(key string, lo, hi, step int, field func(c *Config) *int) settingsRow {
	return settingsRow{key: key, page: pageSettings, kind: rowSlider, min: lo, max: hi, step: step,
		get: func(c *Config) int { return *field(c) },
		set: func(c *Config, v int) { *field(c) = v },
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

// settingsRows lists every row, in page order, for a window opened on orig
func settingsRows(orig Config) []settingsRow {
	o := &orig
	rows := []settingsRow{
		choiceRow(o, "theme", pageSettings, func(*Config) []string { return themeOrder },
			func(c *Config) *string { return &c.Theme.Name }),
		choiceRow(o, "key_style", pageSettings, fixed([]string{"square", "rounded"}),
			func(c *Config) *string { return &c.Theme.KeyStyle }),
		toggleRow("key_shadow", func(c *Config) *bool { return &c.Theme.KeyShadow }),
		{key: "opacity", page: pageSettings, kind: rowSlider, min: int(minOpacity * 100), max: 100, step: 5,
			get: func(c *Config) int { return int(math.Round(c.Window.Opacity * 100)) },
			set: func(c *Config, v int) { c.Window.Opacity = float64(v) / 100 }},
		choiceRow(o, "position", pageSettings, fixed([]string{"bottom", "top"}),
			func(c *Config) *string { return &c.Window.Position }),
		sliderRow("scale", 30, 100, 5, func(c *Config) *int { return &c.Keys.Scale }),
		choiceRow(o, "controller", pageSettings, fixed(controllerChoices),
			func(c *Config) *string { return &c.Gamepad.Controller }),
		choiceRow(o, "key_hints", pageSettings, fixed([]string{"pad", "pad_color", "generic", "text", "off"}),
			func(c *Config) *string { return &c.Theme.KeyHints }),
		toggleRow("legend", func(c *Config) *bool { return &c.Theme.Legend }),
		{key: "mouse", page: pageSettings, kind: rowChoice, choices: fixed(mouseChoices),
			get: func(c *Config) int { return slices.Index(mouseChoices, mouseValue(c)) },
			set: func(c *Config, v int) {
				// off keeps the stick: the nav stick stays where it was
				c.Mouse.Enabled = mouseChoices[v] != "off"
				if c.Mouse.Enabled {
					c.Gamepad.MouseStick = mouseChoices[v]
				}
			}},
		sliderRow("sensitivity", 1, 50, 1, func(c *Config) *int { return &c.Mouse.Sensitivity }),
		sliderRow("curve", 0, 100, 10, func(c *Config) *int { return &c.Mouse.Curve }),
		sliderRow("nav_curve", 0, 100, 10, func(c *Config) *int { return &c.Gamepad.NavCurve }),
		choiceRow(o, "toggle_combo", pageSettings, fixed(comboChoices),
			func(c *Config) *string { return &c.Gamepad.ToggleCombo }),
	}
	for _, a := range buttonActions {
		rows = append(rows, mappingRow(o, a))
	}
	return rows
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
		before := *c
		for i := 1; i < len(r.choices(c)) && *c == before; i++ {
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
		{"window", "opacity", func(c Config) string { return fmtFloat(c.Window.Opacity) }},
		{"keys", "scale", func(c Config) string { return strconv.Itoa(c.Keys.Scale) }},
		{"gamepad", "controller", func(c Config) string { return c.Gamepad.Controller }},
		{"gamepad", "mouse_stick", func(c Config) string { return c.Gamepad.MouseStick }},
		{"gamepad", "nav_curve", func(c Config) string { return strconv.Itoa(c.Gamepad.NavCurve) }},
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
// for Save to write one by one. Unchanged keys are not written.
func configChanges(orig, cfg Config) []configChange {
	var out []configChange
	for _, k := range settingsKeys {
		if v := k.value(cfg); v != k.value(orig) {
			out = append(out, configChange{k.section, k.key, v})
		}
	}
	return out
}
