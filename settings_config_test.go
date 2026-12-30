package main

import (
	"errors"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func parseText(t *testing.T, text string) Config {
	t.Helper()
	cfg := DefaultConfig()
	if err := parseINI(strings.NewReader(text), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Every alias, under every action, reads as its Xbox name, in any case
func TestButtonAliases(t *testing.T) {
	want := map[string]string{
		"south": "a", "east": "b", "west": "x", "north": "y",
		"cross": "a", "circle": "b", "square": "x", "triangle": "y",
		"l1": "lb", "r1": "rb", "l2": "lt", "r2": "rt",
		"share": "select", "create": "select", "options": "start",
	}
	if !reflect.DeepEqual(buttonAliases, want) {
		t.Errorf("aliases %v, want %v", buttonAliases, want)
	}
	table := buttonTable(false)
	for alias, canon := range buttonAliases {
		if _, ok := table[alias]; ok {
			t.Errorf("alias %q is also a button name", alias)
		}
		if _, ok := table[canon]; !ok {
			t.Errorf("alias %q reads as %q, which is not a button", alias, canon)
		}
		for _, a := range buttonActions {
			for _, spelled := range []string{alias, strings.ToUpper(alias)} {
				c := parseText(t, "[gamepad.buttons]\n"+a.key+" = "+spelled+"\n")
				if got := *a.field(&c.Gamepad.Buttons); got != canon {
					t.Errorf("%s = %s reads as %q, want %q", a.key, spelled, got, canon)
				}
			}
		}
	}
}

// Nintendo names are not taken: the file would mean the wrong button
func TestNoNintendoAliases(t *testing.T) {
	for _, name := range []string{"zl", "zr", "plus", "minus", "home", "capture", "l", "r"} {
		c := parseText(t, "[gamepad.buttons]\nposition_toggle = "+name+"\n")
		if len(checkConfig(c)) == 0 {
			t.Errorf("position_toggle = %s is taken as a button (%q)", name, c.Gamepad.Buttons.PositionToggle)
		}
	}
}

func TestComboAliases(t *testing.T) {
	for in, want := range map[string]string{
		"share+options":        "select+start",
		"L1 + R1":              "lb+rb",
		"Cross+Circle+square":  "a+b+x",
		"select+start":         "select+start",
		"guide+up":             "guide+up",
		"":                     "",
		"triangle+north":       "triangle+north", // does not parse: kept as written
		"share+":               "share+",
		"create + dpad_down":   "select+dpad_down",
		"south+east+west+l2":   "a+b+x+lt",
		"r2+options+share+ l1": "rt+start+select+lb",
	} {
		c := parseText(t, "[gamepad]\ntoggle_combo = "+in+"\n")
		if c.Gamepad.ToggleCombo != want {
			t.Errorf("toggle_combo = %q reads as %q, want %q", in, c.Gamepad.ToggleCombo, want)
		}
	}
	// Two names for one button are a duplicate, named as written
	c := parseText(t, "[gamepad]\ntoggle_combo = triangle+north\n")
	if issues := checkConfig(c); len(issues) != 1 || !strings.Contains(issues[0], `"triangle+north"`) ||
		!strings.Contains(issues[0], `duplicate button in toggle_combo: "north"`) {
		t.Errorf("triangle+north: %v, want one duplicate warning naming it as written", issues)
	}
}

// An alias and the Xbox name for one button clash
func TestAliasClash(t *testing.T) {
	c := parseText(t, "[gamepad.buttons]\npress = cross\nclose = a\n")
	if len(buttonClashes(c)) == 0 {
		t.Errorf("press = cross, close = a: no clash (press %q, close %q)", c.Gamepad.Buttons.Press, c.Gamepad.Buttons.Close)
	}
}

// Aliases map to the same evdev codes as the Xbox names, for every
// controller and both driver fixes
func TestAliasCodes(t *testing.T) {
	aliased := "[gamepad.buttons]\npress = south\nclose = circle\nbackspace = west\nspace = triangle\n" +
		"shift = l1\nenter = r1\nleft_click = l2\nright_click = r2\nposition_toggle = options\n"
	canon := "[gamepad.buttons]\npress = a\nclose = b\nbackspace = x\nspace = y\n" +
		"shift = lb\nenter = rb\nleft_click = lt\nright_click = rt\nposition_toggle = start\n"
	for _, ctrl := range controllerChoices {
		for _, xy := range []string{"auto", "true", "false"} {
			for _, ab := range []string{"auto", "true", "false"} {
				head := "[gamepad]\ncontroller = " + ctrl + "\nswap_xy = " + xy + "\nswap_ab = " + ab + "\n"
				a, c := parseText(t, head+aliased), parseText(t, head+canon)
				if a != c {
					t.Fatalf("%s: aliases read as %+v, want %+v", head, a.Gamepad.Buttons, c.Gamepad.Buttons)
				}
				for _, clicks := range []bool{true, false} {
					if got, want := BuildActionMap(a.Gamepad, clicks), BuildActionMap(c.Gamepad, clicks); !reflect.DeepEqual(got, want) {
						t.Errorf("%s clicks %v: action map %+v, want %+v", head, clicks, got, want)
					}
				}
			}
		}
	}
}

// countWrites swaps the file writer for one that counts, failing when fail is set
func countWrites(t *testing.T, fail error) *int {
	t.Helper()
	n := 0
	orig := writeConfig
	writeConfig = func(path string, data []byte) error {
		n++
		if fail != nil {
			return fail
		}
		return orig(path, data)
	}
	t.Cleanup(func() { writeConfig = orig })
	return &n
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: test path
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Save writes every change in one write of the file
func TestSaveValuesOneWrite(t *testing.T) {
	user, _ := isolateConfig(t)
	writeRaw(t, user, "# mine\n[theme]\nname = matrix\n[gamepad.buttons]\npress = a\nclose = b\n", 0600)
	n := countWrites(t, nil)
	changes := []configChange{{"theme", "name", "nord"}, {"gamepad.buttons", "press", "b"},
		{"gamepad.buttons", "close", "a"}, {"mouse", "curve", "40"}}
	if _, err := saveValues(changes, true); err != nil {
		t.Fatal(err)
	}
	if *n != 1 {
		t.Errorf("%d writes for %d changes, want 1", *n, len(changes))
	}
	want := "# mine\n[theme]\nname = nord\n[gamepad.buttons]\npress = b\nclose = a\n\n[mouse]\ncurve = 40\n"
	if got := readFile(t, user); got != want {
		t.Errorf("file\n%s\nwant\n%s", got, want)
	}
	// A later key's own note in the old file (curve = abc) is not "another setting"
	writeRaw(t, user, "[theme]\nname = matrix\n[mouse]\ncurve = abc\n", 0600)
	if _, err := saveValues([]configChange{{"theme", "name", "nord"}, {"mouse", "curve", "40"}}, false); err != nil {
		t.Errorf("save over a bad curve refused: %v", err)
	}
	if got := readFile(t, user); got != "[theme]\nname = nord\n[mouse]\ncurve = 40\n" {
		t.Errorf("file\n%s", got)
	}
}

// A change that would move other settings stops the whole save, the
// changes before it included
func TestSaveValuesAllOrNothing(t *testing.T) {
	user, _ := isolateConfig(t)
	in := "[theme]\nname = matrix\nkey_style = square\nkey_shadow = false\n"
	writeRaw(t, user, in, 0600)
	n := countWrites(t, nil)
	// the second value ends the section early: key_shadow would land in [mouse]
	_, err := saveValues([]configChange{{"theme", "name", "nord"}, {"theme", "key_style", "rounded\n[mouse]"}}, false)
	if err == nil {
		t.Error("save took a change that moves key_shadow")
	}
	if *n != 0 || readFile(t, user) != in {
		t.Errorf("%d writes, file\n%s\nwant it as it was", *n, readFile(t, user))
	}
	countWrites(t, errors.New("disk full"))
	if _, err := saveValues([]configChange{{"theme", "name", "nord"}}, false); err == nil {
		t.Error("a failed write is not reported")
	}
	if readFile(t, user) != in {
		t.Error("file changed after a failed write")
	}
}

// A checked save refuses changes that, with the file's own values, break a
// rule the file kept, and lets through rules the file already broke
func TestSaveValuesChecked(t *testing.T) {
	user, _ := isolateConfig(t)
	in := "[window]\nmargin = -5\n[gamepad.buttons]\nbackspace = y\nspace = x\n"
	writeRaw(t, user, in, 0600)
	clash := []configChange{{"gamepad.buttons", "press", "y"}}
	if _, err := saveValues(clash, true); err == nil || !strings.Contains(err.Error(), "press") {
		t.Errorf("press on y, which the file gives backspace: err %v, want refused", err)
	}
	if readFile(t, user) != in {
		t.Error("refused save changed the file")
	}
	if _, err := saveValues([]configChange{{"theme", "name", "nord"}}, true); err != nil {
		t.Errorf("theme change refused over the file's own bad margin: %v", err)
	}
	if _, err := saveValues(clash, false); err != nil {
		t.Errorf("unchecked save (the keyboard's own) refused: %v", err)
	}
}

func TestNewIssues(t *testing.T) {
	def := DefaultConfig()
	bad := def
	bad.Window.Margin = -5
	worse := bad
	worse.Gamepad.Buttons.Press = "b"
	if got := newIssues(def, def); got != nil {
		t.Errorf("no change: %v", got)
	}
	if got := newIssues(bad, bad); got != nil {
		t.Errorf("a rule broken before and after: %v", got)
	}
	if got := newIssues(bad, worse); len(got) != 1 || !strings.Contains(got[0], "press") {
		t.Errorf("new clash: %v, want one issue about press", got)
	}
	// A file with a clash: a second one is new, keeping or fixing the first is not
	worst := worse
	worst.Gamepad.Buttons.Space = "x"
	if got := newIssues(worse, worst); len(got) != 1 || !strings.Contains(got[0], "space") {
		t.Errorf("second clash: %v, want one issue about space", got)
	}
	if got := newIssues(worst, worse); got != nil {
		t.Errorf("one of two clashes fixed: %v", got)
	}
	if got := newIssues(worse, worse); got != nil {
		t.Errorf("same clash before and after: %v", got)
	}
	// Three actions on x; moving the first away leaves a clash whose text is
	// new ("space and shift"), but no new user on a shared button
	three := def
	three.Gamepad.Buttons.Backspace, three.Gamepad.Buttons.Space, three.Gamepad.Buttons.Shift = "x", "x", "x"
	two := three
	two.Gamepad.Buttons.Backspace = "select"
	if got := newIssues(three, two); got != nil {
		t.Errorf("one of three actions moved off x: %v", got)
	}
	if got := newIssues(two, three); len(got) != 1 {
		t.Errorf("backspace moved onto x with two others: %v, want one issue", got)
	}
}

// A file with an alias keeps it when Save does not touch that key; a key
// Save changes is written with the Xbox name
func TestSaveKeepsAlias(t *testing.T) {
	user, _ := isolateConfig(t)
	writeRaw(t, user, "[gamepad.buttons]\npress = cross\nclose = circle\nshift = l2\nenter = r2\n", 0600)
	orig := parseText(t, readFile(t, user))
	cfg := orig
	assignButton(&cfg.Gamepad.Buttons, "shift", "rt")
	ch := configChanges(orig, cfg)
	if _, err := saveValues(ch, true); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, user)
	if !strings.Contains(got, "press = cross\nclose = circle\n") {
		t.Errorf("aliases of untouched keys rewritten:\n%s", got)
	}
	if !strings.Contains(got, "shift = rt\nenter = lt\n") {
		t.Errorf("swap not written with Xbox names (changes %v):\n%s", ch, got)
	}
	if parseText(t, got) != cfg {
		t.Errorf("file reads back as %+v, want %+v", parseText(t, got).Gamepad.Buttons, cfg.Gamepad.Buttons)
	}
}

func TestFileChanges(t *testing.T) {
	orig := DefaultConfig()
	mine := orig
	mine.Theme.Name = "nord"
	mine.Mouse.Curve = 40
	disk := orig
	disk.Theme.Name = "gameboy"     // changed under me: conflict
	disk.Window.Position = "top"    // I do not write it: no conflict
	disk.Mouse.Curve = 40           // changed to my value: no conflict
	disk.Gamepad.Controller = "ps4" // I do not write it
	got := fileChanges(orig, disk, mine)
	want := []configChange{{"theme", "name", "gameboy"}}
	if !slices.Equal(got, want) {
		t.Errorf("conflicts %v, want %v", got, want)
	}
	if got := fileChanges(orig, orig, mine); got != nil {
		t.Errorf("file unchanged: conflicts %v", got)
	}
	if got := fileChanges(orig, disk, orig); got != nil {
		t.Errorf("nothing to save: conflicts %v", got)
	}
}

// The keyboard's own saves are not checked: a save goes in over a file the
// window's Save would refuse
func TestSaveValueUnchecked(t *testing.T) {
	user, _ := isolateConfig(t)
	writeRaw(t, user, "[gamepad.buttons]\nclose = b\n", 0600)
	saveValue("gamepad.buttons", "press", "b")
	if got := readFile(t, user); !strings.Contains(got, "press = b") {
		t.Errorf("keyboard save refused:\n%s", got)
	}
}

// Slider ends are the config rule's ends: the rule takes both ends and
// refuses one step past each
func TestSliderRangeFromRules(t *testing.T) {
	sliders := 0
	for _, r := range settingsRows(DefaultConfig()) {
		if r.kind != rowSlider {
			continue
		}
		sliders++
		lo, hi := ruleRange(r.key)
		scale := 1.0
		if r.key == "opacity" || r.key == "deadzone" {
			scale = 100
		}
		if r.key == "margin" {
			if r.max != marginMax || float64(r.max) >= hi {
				t.Errorf("margin: slider ends at %d, want %d, under the rule's %v", r.max, marginMax, hi)
			}
			hi = float64(r.max) // the rule allows more
		}
		if float64(r.min) != math.Round(lo*scale) || float64(r.max) != math.Round(hi*scale) {
			t.Errorf("%s: slider %d..%d, rule %v..%v", r.key, r.min, r.max, lo, hi)
		}
		for v, bad := range map[int]bool{r.min: false, r.max: false, r.min - 1: true, r.max + 1: r.key != "margin"} {
			c := DefaultConfig()
			r.set(&c, v)
			if got := len(checkConfig(c)) > 0; got != bad {
				t.Errorf("%s = %d: rule broken %v, want %v", r.key, v, got, bad)
			}
		}
		if r.min == r.max || (r.max-r.min)%r.step != 0 {
			t.Errorf("%s: step %d does not reach %d from %d", r.key, r.step, r.max, r.min)
		}
	}
	for key, want := range map[string][2]int{"deadzone": {5, 65}, "long_press_ms": {200, 2000}, "mode_hold_ms": {2000, 5000},
		"padding": {0, 20}, "repeat_delay_ms": {200, 2000}} {
		if r := settingsRow1(t, key); r.min != want[0] || r.max != want[1] {
			t.Errorf("%s: slider %d..%d, want %v (no lock-out ends)", key, r.min, r.max, want)
		}
	}
	if sliders != 12 {
		t.Errorf("%d sliders, want 12", sliders)
	}
}

func TestRuleRangeMissing(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic for a key with no rule")
		}
	}()
	ruleRange("theme")
}

// Rows per page: three pages of rows and the pad test with none, none over
// eleven rows, the new rows where the plan puts them
func TestSettingsPages(t *testing.T) {
	pages := map[int][]string{}
	for _, r := range settingsRows(DefaultConfig()) {
		pages[r.page] = append(pages[r.page], r.key)
	}
	want := map[int][]string{
		pageLook: {"theme", "key_style", "key_shadow", "opacity", "scale", "position", "margin", "key_hints", "legend",
			"layout", "padding"},
		pagePad:   {"controller", "nav_curve", "deadzone", "long_press_ms", "mode_hold_ms", "repeat_delay_ms", "repeat_rate_ms"},
		pageMouse: {"mouse", "sensitivity", "curve"},
		pageButtons: {"press", "close", "backspace", "space", "shift", "enter", "left_click", "right_click", "position_toggle",
			"toggle_combo"},
	}
	if !reflect.DeepEqual(pages, want) {
		t.Errorf("pages %v\nwant %v", pages, want)
	}
	for p, keys := range pages {
		if len(keys) > settingsMaxRows {
			t.Errorf("page %d: %d rows, the layout draws %d", p, len(keys), settingsMaxRows)
		}
	}
	if len(pageLabels) != len(want)+2 || pageLabels[pageTest] != "Pad Test" {
		t.Errorf("page labels %q for %d pages of rows and the pad test", pageLabels, len(want))
	}
}

// Every row has a label, and every value of every row a text
func TestSettingsTexts(t *testing.T) {
	for name, start := range settingsStarts() {
		for _, r := range settingsRows(start) {
			if rowLabels[r.key] == "" {
				t.Errorf("row %s has no label", r.key)
			}
			c := start
			seen := map[string]bool{}
			for range 120 {
				v := valueText(r, &c)
				if v == "" || v == "?" || strings.Contains(v, "_") {
					t.Errorf("%s, %s: value text %q", name, r.key, v)
				}
				seen[v] = true
				changeRow(r, &c, 1)
			}
			if len(seen) < 2 && name == "default" {
				t.Errorf("%s, %s: one text %v for every value", name, r.key, seen)
			}
		}
	}
}

// On-screen names are title case: joining words stay small, except first
func TestTitleCase(t *testing.T) {
	for in, want := range map[string]string{
		"pad icons in color": "Pad Icons in Color", "and more": "And More", "release to type": "Release to Type",
		"a tale of the sea or sky": "A Tale of the Sea or Sky", "shift (hold)": "Shift (Hold)",
		"show/hide combo": "Show/Hide Combo", "élan": "Élan", "": "",
	} {
		if got := titleCase(in); got != want {
			t.Errorf("titleCase(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"tokyo_night": "Tokyo Night", "ayu_dark": "Ayu Dark", "nord": "Nord"} {
		if got := themeTitle(in); got != want {
			t.Errorf("themeTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every name the keyboard and the settings window show is title case
func TestOnScreenNamesTitleCase(t *testing.T) {
	var names []string
	names = append(names, pageLabels...)
	for _, l := range rowLabels {
		names = append(names, l)
	}
	for _, m := range choiceTexts {
		for _, l := range m {
			names = append(names, l)
		}
	}
	cfg, p := DefaultConfig(), ControllerProfiles[ProfileXbox]
	cfg.Gamepad.Buttons.Press = "a"
	for _, it := range BuildLegend(cfg, "pad", p, false, bothSticks) {
		names = append(names, it.Text)
	}
	for _, it := range BuildPopupHint(cfg.Gamepad, "pad", p) {
		names = append(names, it.Label)
	}
	for _, it := range append(settingsFooter("a", "b", true, true), noPadFooter()...) {
		names = append(names, it.text)
	}
	names = append(names, noPadTitle, buttonText("dpad_up"), unsavedNote, noChangesNote, restartingNote, savedNote, nextStartNote,
		noRestartNote, notBackNote, tookFileNote, movedTag, conflictTitle, notSavedTitle, notDeletedTitle, keepMineChoice, useFileChoice,
		saveChoice, discardChoice, backChoice, dialogPickText, dialogBackText)
	names = append(names, BuildSuperHint(cfg.Gamepad, "pad", p)[0].Label)
	for _, n := range names {
		if n != titleCase(n) {
			t.Errorf("%q is not title case (%q)", n, titleCase(n))
		}
	}
}

// A theme change flashes the theme's shown name, not its config name
func TestThemeFlashTitle(t *testing.T) {
	r := &Renderer{texCache: map[texCacheKey]texCacheEntry{}}
	r.SetTheme(Themes["tokyo_night"])
	if r.flashText != "Tokyo Night" {
		t.Errorf("flash %q, want \"Tokyo Night\"", r.flashText)
	}
}

func TestValueText(t *testing.T) {
	c := DefaultConfig()
	c.Window.Opacity = 0.8
	c.Gamepad.Deadzone = 0.25
	c.Gamepad.LongPressMs = 500
	c.Gamepad.ToggleCombo = "select+dpad_up"
	c.Gamepad.Buttons.PositionToggle = ""
	c.Gamepad.Buttons.Shift = "lb"
	c.Gamepad.Controller = "nintendo"
	c.Theme.Name = "steam_green"
	c.Mouse.Enabled, c.Gamepad.MouseStick = true, "left"
	c.Theme.KeyShadow = false
	c.Mouse.Sensitivity = 7
	for key, want := range map[string]string{
		"opacity": "80 %", "deadzone": "25 %", "long_press_ms": "500 ms", "toggle_combo": "Select + D-pad Up",
		"position_toggle": "Off", "shift": "LB", "controller": "Nintendo", "theme": "Steam Green",
		"mouse": "Left Stick", "key_shadow": "Off", "sensitivity": "7", "press": "A", "key_hints": "Pad Icons",
	} {
		if got := valueText(settingsRowOn(t, c, key), &c); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
	// a hand value off the grid shows as itself, not one less
	c.Gamepad.Deadzone, c.Window.Opacity = 0.29, 0.57
	if got := valueText(settingsRowOn(t, c, "deadzone"), &c); got != "29 %" {
		t.Errorf("deadzone 0.29: %q", got)
	}
	if got := valueText(settingsRowOn(t, c, "opacity"), &c); got != "57 %" {
		t.Errorf("opacity 0.57: %q", got)
	}
	c.Gamepad.ToggleCombo = "guide+up"
	if got := valueText(settingsRowOn(t, c, "toggle_combo"), &c); got != "Guide + D-pad Up" {
		t.Errorf("guide+up: %q", got)
	}
	c.Gamepad.ToggleCombo = ""
	if got := valueText(settingsRowOn(t, c, "toggle_combo"), &c); got != "Off" {
		t.Errorf("no combo: %q, want Off", got)
	}
}

// A tiny value out of range shows as itself, not rounded into the range
func TestDeadzoneMessage(t *testing.T) {
	c := DefaultConfig()
	c.Gamepad.Deadzone = 0.001
	if issues := checkConfig(c); len(issues) != 1 || !strings.Contains(issues[0], "deadzone 0.001 out of range [0.05,0.65]") {
		t.Errorf("issues %q", issues)
	}
}
