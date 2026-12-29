package main

import (
	"slices"
	"strings"
	"testing"
)

func settingsRow1(t *testing.T, key string) settingsRow {
	t.Helper()
	return settingsRowOn(t, DefaultConfig(), key)
}

func settingsRowOn(t *testing.T, orig Config, key string) settingsRow {
	t.Helper()
	for _, r := range settingsRows(orig) {
		if r.key == key {
			return r
		}
	}
	t.Fatalf("no row %q", key)
	return settingsRow{}
}

// Starting points for the walks: defaults, the mouse off, Position off, values set by hand,
// and actions on stick clicks the mouse does not use while it is off
func settingsStarts() map[string]Config {
	def := DefaultConfig()
	mouseOff := def
	mouseOff.Mouse.Enabled = false
	posOff := def
	posOff.Gamepad.Buttons.PositionToggle = ""
	hand := def
	hand.Gamepad.ToggleCombo = "guide+a"
	hand.Window.Opacity = 0.93
	hand.Mouse.Curve = 35
	hand.Gamepad.MouseStick = "left"
	hand.Theme.Legend = true
	hand.Gamepad.Deadzone = 0.27
	hand.Keys.RepeatDelayMs = 333
	hand.Gamepad.LongPressMs = 230
	hand.Keys.Padding = 7
	hand.Window.Margin = 333
	posL3 := mouseOff
	posL3.Gamepad.MouseStick = "left"
	posL3.Gamepad.Buttons.PositionToggle = "l3"
	pressR3 := mouseOff
	pressR3.Gamepad.Buttons.Press = "r3"
	return map[string]Config{"default": def, "mouse off": mouseOff, "position off": posOff, "by hand": hand,
		"position on l3": posL3, "press on r3": pressR3}
}

// The file text Save would leave: the old file with each change written into it, parsed again
func savedConfig(t *testing.T, orig, cfg Config) Config {
	t.Helper()
	var b strings.Builder
	if err := writeINI(&b, orig); err != nil {
		t.Fatal(err)
	}
	data := []byte(b.String())
	for _, ch := range configChanges(orig, cfg) {
		data = setINIValue(data, ch.section, ch.key, ch.value)
	}
	got := DefaultConfig()
	if err := parseINI(strings.NewReader(string(data)), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// Every step of every row, both ways, from each start: the config stays
// valid, no button clashes, and Save writes exactly what changed.
func TestSettingsWalkEveryRow(t *testing.T) {
	for name, start := range settingsStarts() {
		if issues := checkConfig(start); len(issues) > 0 {
			t.Fatalf("start %s is not valid: %v", name, issues)
		}
		for _, r := range settingsRows(start) {
			for _, dir := range []int{1, -1} {
				c := start
				for i := range 60 {
					before := c
					changeRow(r, &c, dir)
					if issues := checkConfig(c); len(issues) > 0 {
						t.Fatalf("%s, %s %+d step %d: %v", name, r.key, dir, i, issues)
					}
					if c == before {
						continue // a slider at its end
					}
					if len(configChanges(before, c)) == 0 {
						t.Fatalf("%s, %s %+d step %d: the row changed the config but Save writes nothing", name, r.key, dir, i)
					}
					if got := savedConfig(t, start, c); got != c {
						t.Fatalf("%s, %s %+d step %d: saved file reads back as\n%+v\nwant\n%+v", name, r.key, dir, i, got, c)
					}
				}
			}
		}
	}
}

func TestChoiceRowWraps(t *testing.T) {
	r := settingsRow1(t, "theme")
	c := DefaultConfig()
	for range themeOrder {
		changeRow(r, &c, 1)
	}
	if c.Theme.Name != DefaultConfig().Theme.Name {
		t.Errorf("after %d steps the theme is %q, want back at %q", len(themeOrder), c.Theme.Name, DefaultConfig().Theme.Name)
	}
	c.Theme.Name = themeOrder[0]
	changeRow(r, &c, -1)
	if c.Theme.Name != themeOrder[len(themeOrder)-1] {
		t.Errorf("back from the first theme: %q, want the last, %q", c.Theme.Name, themeOrder[len(themeOrder)-1])
	}
}

func TestSliderRow(t *testing.T) {
	for _, tc := range []struct {
		key  string
		from float64
		dir  int
		want float64
	}{
		{key: "sensitivity", from: 50, dir: 1, want: 50},
		{key: "sensitivity", from: 1, dir: -1, want: 1},
		{key: "sensitivity", from: 10, dir: 1, want: 11},
		{key: "curve", from: 35, dir: 1, want: 40},
		{key: "curve", from: 35, dir: -1, want: 30},
		{key: "curve", from: 30, dir: -1, want: 20},
		{key: "nav_curve", from: 100, dir: 1, want: 100},
		{key: "scale", from: 30, dir: -1, want: 30},
		{key: "scale", from: 50, dir: 1, want: 55},
		{key: "opacity", from: 0.95, dir: 1, want: 1},
		{key: "opacity", from: 1, dir: 1, want: 1},
		{key: "opacity", from: 0.5, dir: -1, want: 0.5},
		{key: "opacity", from: 0.93, dir: -1, want: 0.9},
		{key: "opacity", from: 0.93, dir: 1, want: 0.95},
		{key: "deadzone", from: 0.27, dir: 1, want: 0.3},
		{key: "deadzone", from: 0.05, dir: -1, want: 0.05},
		{key: "deadzone", from: 0.65, dir: 1, want: 0.65},
		{key: "deadzone", from: 0.62, dir: 1, want: 0.65},
		{key: "deadzone", from: 0, dir: 1, want: 0.05},
		{key: "long_press_ms", from: 200, dir: -1, want: 200},
		{key: "long_press_ms", from: 260, dir: 1, want: 300},
		{key: "long_press_ms", from: 2000, dir: 1, want: 2000},
		{key: "long_press_ms", from: 5000, dir: -1, want: 2000},
		{key: "repeat_delay_ms", from: 2000, dir: 1, want: 2000},
		{key: "repeat_delay_ms", from: 200, dir: -1, want: 200},
		{key: "margin", from: 0, dir: -1, want: 0},
		{key: "margin", from: 15, dir: 1, want: 20},
		{key: "margin", from: 200, dir: 1, want: 200},
		{key: "padding", from: 4, dir: 1, want: 5},
		{key: "padding", from: 20, dir: 1, want: 20},
		{key: "repeat_delay_ms", from: 333, dir: -1, want: 300},
		{key: "repeat_rate_ms", from: 20, dir: -1, want: 20},
		{key: "repeat_rate_ms", from: 40, dir: 1, want: 50},
	} {
		c := DefaultConfig()
		r := settingsRow1(t, tc.key)
		// floats in the file: set and read them there
		switch tc.key {
		case "opacity":
			c.Window.Opacity = tc.from
		case "deadzone":
			c.Gamepad.Deadzone = tc.from
		default:
			r.set(&c, int(tc.from))
		}
		changeRow(r, &c, tc.dir)
		got := float64(r.get(&c))
		switch tc.key {
		case "opacity":
			got = c.Window.Opacity
		case "deadzone":
			got = c.Gamepad.Deadzone
		}
		if got != tc.want {
			t.Errorf("%s from %v %+d: %v, want %v", tc.key, tc.from, tc.dir, got, tc.want)
		}
	}
}

// A larger edge gap set by hand can be left and reached again, and is not lowered by a step up
func TestMarginByHand(t *testing.T) {
	c := DefaultConfig()
	c.Window.Margin = 500
	r := settingsRowOn(t, c, "margin")
	for i, want := range []int{500, 490, 500} {
		changeRow(r, &c, []int{1, -1, 1}[i])
		if c.Window.Margin != want {
			t.Errorf("step %d: margin %d, want %d", i, c.Window.Margin, want)
		}
	}
}

func TestToggleRow(t *testing.T) {
	r := settingsRow1(t, "key_shadow")
	c := DefaultConfig()
	changeRow(r, &c, 1)
	if c.Theme.KeyShadow {
		t.Error("key_shadow did not turn off")
	}
	changeRow(r, &c, -1)
	if !c.Theme.KeyShadow {
		t.Error("key_shadow did not turn on again")
	}
}

// The mouse row sets two keys; off keeps the stick, so the nav stick does not move
func TestMouseRow(t *testing.T) {
	r := settingsRow1(t, "mouse")
	c := DefaultConfig()
	var got []string
	for range 3 {
		changeRow(r, &c, 1)
		got = append(got, mouseValue(&c)+"/"+c.Gamepad.MouseStick)
	}
	want := []string{"left/left", "off/left", "right/right"}
	if !slices.Equal(got, want) {
		t.Errorf("mouse row steps %v, want %v", got, want)
	}
	if !c.Mouse.Enabled {
		t.Error("mouse still off after the row came round to right")
	}
}

// A choice set by hand in the file is among the choices, so the row shows
// it, and stays there after stepping off it, so it can be picked again
func TestChoiceRowKeepsHandValue(t *testing.T) {
	c := DefaultConfig()
	c.Gamepad.ToggleCombo = "guide+a"
	r := settingsRowOn(t, c, "toggle_combo")
	if i := r.get(&c); i < 0 || r.choices(&c)[i] != "guide+a" {
		t.Fatalf("combo set by hand: index %d in %q", i, r.choices(&c))
	}
	changeRow(r, &c, 1)
	if c.Gamepad.ToggleCombo != "" {
		t.Errorf("one step on from the hand combo: %q, want the first choice (off)", c.Gamepad.ToggleCombo)
	}
	changeRow(r, &c, -1)
	if c.Gamepad.ToggleCombo != "guide+a" {
		t.Errorf("one step back: %q, want the hand combo again", c.Gamepad.ToggleCombo)
	}
}

// The mouse cannot come on while an action is on a stick click it would take
func TestMouseRowRefusesClash(t *testing.T) {
	for _, name := range []string{"position on l3", "press on r3"} {
		c := settingsStarts()[name]
		r := settingsRowOn(t, c, "mouse")
		for range 3 {
			changeRow(r, &c, 1)
			if c.Mouse.Enabled {
				t.Errorf("%s: the mouse came on (stick %s): %v", name, c.Gamepad.MouseStick, checkConfig(c))
			}
		}
	}
}

func buttonValues(b ButtonsConfig) []string {
	var out []string
	for _, a := range buttonActions {
		out = append(out, *a.field(&b))
	}
	slices.Sort(out)
	return out
}

// Every action on every button: the two actions trade buttons, none is
// left without one, and no button has two actions.
func TestAssignButtonSwaps(t *testing.T) {
	for _, start := range []ButtonsConfig{DefaultConfig().Gamepad.Buttons, settingsStarts()["position off"].Gamepad.Buttons} {
		for _, a := range buttonActions {
			for _, button := range mappingButtons {
				b := start
				moved := assignButton(&b, a.key, button)
				c := DefaultConfig()
				c.Gamepad.Buttons = b
				if clashes := buttonClashes(c); len(clashes) > 0 {
					t.Errorf("%s on %s: %v", a.key, button, clashes)
				}
				changed := b != start
				for _, o := range buttonActions {
					switch {
					case o.key == a.key:
					case o.key == moved:
						if *o.field(&b) != *a.field(&start) {
							t.Errorf("%s on %s: %s took %q, want %s's old %q", a.key, button, o.key, *o.field(&b), a.key, *a.field(&start))
						}
					case *o.field(&b) != *o.field(&start):
						t.Errorf("%s on %s: %s moved to %q without a swap", a.key, button, o.key, *o.field(&b))
					}
				}
				if moved != "" && !slices.Equal(buttonValues(b), buttonValues(start)) {
					t.Errorf("%s on %s: a swap changed the buttons in use: %v, before %v", a.key, button, buttonValues(b), buttonValues(start))
				}
				if !changed && *a.field(&start) != button {
					// only refused when the other action could not take "off"
					if *a.field(&start) != "" {
						t.Errorf("%s on %s: refused, but %s had a button to give", a.key, button, a.key)
					}
					continue
				}
				if *a.field(&b) != button {
					t.Errorf("%s on %s: the action is on %q", a.key, button, *a.field(&b))
				}
				if moved != "" && *a.field(&start) == button {
					t.Errorf("%s on its own button %s moved %s", a.key, button, moved)
				}
			}
		}
	}
}

func TestAssignButtonNamesTheMovedAction(t *testing.T) {
	b := DefaultConfig().Gamepad.Buttons
	if moved := assignButton(&b, "press", "b"); moved != "close" {
		t.Errorf("press on b moved %q, want close", moved)
	}
	if b.Press != "b" || b.Close != "a" {
		t.Errorf("press on b: press %q, close %q, want b and a", b.Press, b.Close)
	}
}

// Position off has no button to give: a button another action needs is
// stepped over, and a required action is never set off.
func TestMappingRowOff(t *testing.T) {
	r := settingsRow1(t, "position_toggle")
	c := settingsStarts()["position off"]
	changeRow(r, &c, 1)
	if c.Gamepad.Buttons.PositionToggle != "start" {
		t.Errorf("position from off, one step: %q, want start (a to lb are taken)", c.Gamepad.Buttons.PositionToggle)
	}
	b := DefaultConfig().Gamepad.Buttons
	if moved := assignButton(&b, "press", ""); moved != "" || b.Press != "a" {
		t.Errorf("press set off: press %q, moved %q", b.Press, moved)
	}
	b.PositionToggle = ""
	before := b
	if moved := assignButton(&b, "position_toggle", "a"); moved != "" || b != before {
		t.Errorf("position from off on a: %+v, moved %q, want no change", b, moved)
	}
}

func TestConfigChangesOnlyChanged(t *testing.T) {
	c := settingsStarts()["by hand"]
	if ch := configChanges(c, c); len(ch) != 0 {
		t.Errorf("no change, but Save writes %v", ch)
	}
	d := c
	d.Theme.Name = "gameboy"
	d.Gamepad.Buttons.Press, d.Gamepad.Buttons.Close = "b", "a"
	got := configChanges(c, d)
	want := []configChange{{"theme", "name", "gameboy"}, {"gamepad.buttons", "press", "b"}, {"gamepad.buttons", "close", "a"}}
	if !slices.Equal(got, want) {
		t.Errorf("changes %v, want %v", got, want)
	}
}

// A value a row cannot show exactly (opacity 0.93 at 5 % steps) is not
// rewritten when the row is not touched
func TestConfigChangesKeepUntouchedValue(t *testing.T) {
	c := settingsStarts()["by hand"]
	d := c
	changeRow(settingsRowOn(t, c, "theme"), &d, 1)
	got := configChanges(c, d)
	if len(got) != 1 || got[0].key != "name" {
		t.Errorf("only the theme changed, but Save writes %v", got)
	}
}
