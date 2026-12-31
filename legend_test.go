package main

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func runes(s string) (n int32) {
	for range s {
		n++
	}
	return n
}

func legendItem(items []LegendItem, text string) (LegendItem, bool) {
	for _, it := range items {
		if it.Text == text {
			return it, true
		}
	}
	return LegendItem{}, false
}

// The default Xbox legend: only what no key shows, typing first
func TestLegendDefault(t *testing.T) {
	got := BuildLegend(DefaultConfig(), "pad", ControllerProfiles[ProfileXbox], false, bothSticks)
	want := []LegendItem{
		{Chips: []KeyBadge{{Label: "A", Icon: "⇓"}}, Text: "Type"},
		{Chips: []KeyBadge{{Label: "D-pad", Icon: iconDpad}, {Label: "LS", Icon: iconLStick}}, Text: "Move"},
		{Chips: []KeyBadge{{Label: "RS", Icon: iconRStick}}, Text: "Mouse"},
		{Chips: []KeyBadge{{Label: "RB", Icon: "↙"}, {Label: "RSB", Icon: "↻"}}, Text: "L Click"},
		{Chips: []KeyBadge{{Label: "LB", Icon: "↘"}}, Text: "R Click"},
		{Chips: []KeyBadge{{Label: "Menu", Icon: "⇻"}}, Text: "Flip"},
		{Chips: []KeyBadge{{Label: "B", Icon: "⇒"}}, Text: "Close"},
		{Chips: []KeyBadge{{Label: "B", Icon: "⇒"}}, Clock: true, Text: "Mouse Mode"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("legend:\n got %+v\nwant %+v", got, want)
	}
}

// Actions a key shows are left out with key hints on, listed with hints off
func TestLegendLeavesOutKeyHints(t *testing.T) {
	keyed := []string{"Delete", "Space", "Enter", "Shift (Hold)", "Caps Lock"}
	cfg := DefaultConfig()
	for _, hints := range []string{"pad", "pad_color", "generic", "text"} {
		for id, p := range ControllerProfiles {
			for _, text := range keyed {
				if _, ok := legendItem(BuildLegend(cfg, hints, p, false, bothSticks), text); ok {
					t.Errorf("%s %s: legend lists %q, which a key already shows", hints, id, text)
				}
			}
		}
	}
	off := BuildLegend(cfg, "off", ControllerProfiles[ProfilePlayStation], false, bothSticks)
	pad := BuildLegend(cfg, "pad", ControllerProfiles[ProfilePlayStation], false, bothSticks)
	wantChip := map[string]KeyBadge{
		"Delete": {Label: "□", Icon: "⇠"}, "Space": {Label: "△", Icon: "⇡"},
		"Enter": {Label: "R2", Icon: "↳"}, "Shift (Hold)": {Label: "L2", Icon: "↲"},
		"Caps Lock": {Label: "L3", Icon: "⇯"},
	}
	for _, text := range keyed {
		it, ok := legendItem(off, text)
		if !ok || len(it.Chips) != 1 || it.Chips[0] != wantChip[text] {
			t.Errorf("off: %q is %+v (listed %v), want %+v", text, it, ok, wantChip[text])
		}
	}
	var texts []string
	for _, it := range off {
		texts = append(texts, it.Text)
	}
	wantTexts := []string{"Type", "Delete", "Space", "Enter", "Shift (Hold)", "Caps Lock",
		"Move", "Mouse", "L Click", "R Click", "Flip", "Close", "Mouse Mode"}
	if !reflect.DeepEqual(texts, wantTexts) {
		t.Errorf("off: %q, want %q", texts, wantTexts)
	}
	for _, it := range pad {
		if o, ok := legendItem(off, it.Text); !ok || !reflect.DeepEqual(o, it) {
			t.Errorf("off: %q is %+v, want it as with pad: %+v", it.Text, o, it)
		}
	}
}

// Each style draws the buttons as the keys do.
func TestLegendStyles(t *testing.T) {
	cfg := DefaultConfig()
	ps := ControllerProfiles[ProfilePlayStation]
	typeChip := func(hints string) KeyBadge {
		it, _ := legendItem(BuildLegend(cfg, hints, ps, false, bothSticks), "Type")
		return it.Chips[0]
	}
	if got, want := typeChip("pad"), (KeyBadge{Label: "✕", Icon: "⇣"}); got != want {
		t.Errorf("pad: %+v, want %+v", got, want)
	}
	if got, want := typeChip("pad_color"), (KeyBadge{Label: "✕", Icon: "⇣", Color: c(90, 140, 220)}); got != want {
		t.Errorf("pad_color: %+v, want %+v", got, want)
	}
	if got, want := typeChip("text"), (KeyBadge{Label: "✕"}); got != want {
		t.Errorf("text: %+v, want %+v", got, want)
	}
	// generic: the generic glyphs whatever the pad, as on the keys
	if got, want := typeChip("generic"), (KeyBadge{Label: "A", Icon: buttonTable(false)["a"].Glyph}); got != want {
		t.Errorf("generic: %+v, want %+v", got, want)
	}
	text := BuildLegend(cfg, "text", ps, false, bothSticks)
	if it, _ := legendItem(text, "Move"); !reflect.DeepEqual(it.Chips, []KeyBadge{{Label: textDpad}, {Label: "LS"}}) {
		t.Errorf("text: Move on %+v, want the names alone", it.Chips)
	}
	for _, it := range text {
		for _, ch := range it.Chips {
			if ch.Icon != "" || ch.Color != (Color{}) {
				t.Errorf("text: %q has %+v, want a name in theme colors", it.Text, ch)
			}
		}
	}
	for _, it := range BuildLegend(cfg, "pad", ps, false, bothSticks) {
		for _, ch := range it.Chips {
			if ch.Icon == "" || ch.Label == "" || ch.Color != (Color{}) {
				t.Errorf("pad: %q has %+v, want an icon in theme colors and a name without Promptfont", it.Text, ch)
			}
		}
	}
}

// The legend follows the config: remaps, empty buttons, mouse, daemon mode
func TestLegendFollowsConfig(t *testing.T) {
	x := ControllerProfiles[ProfileXbox]

	cfg := DefaultConfig()
	cfg.Gamepad.Buttons.Press, cfg.Gamepad.Buttons.Close = "b", "a"
	cfg.Gamepad.Buttons.PositionToggle, cfg.Gamepad.Buttons.LeftClick = "", ""
	got := BuildLegend(cfg, "pad", x, true, bothSticks)
	if it, _ := legendItem(got, "Type"); it.Chips[0].Label != "B" {
		t.Errorf("press = b: Type on %+v", it.Chips)
	}
	if it, ok := legendItem(got, "Hide"); !ok || it.Chips[0].Label != "A" {
		t.Errorf("daemon, close = a: Hide is %+v (listed %v)", it, ok)
	}
	if _, ok := legendItem(got, "Close"); ok {
		t.Error("daemon: legend says Close, want Hide")
	}
	if _, ok := legendItem(got, "Flip View"); ok {
		t.Error("position_toggle empty: still listed")
	}
	if it, _ := legendItem(got, "L Click"); len(it.Chips) != 1 || it.Chips[0].Label != "RSB" {
		t.Errorf("left_click empty: Left click on %+v, want the mouse stick's click alone", it.Chips)
	}

	cfg = DefaultConfig()
	cfg.Gamepad.MouseStick = "left"
	cfg.Theme.KeyHints = "off"
	got = BuildLegend(cfg, "off", x, false, bothSticks)
	if it, _ := legendItem(got, "Mouse"); it.Chips[0].Icon != iconLStick {
		t.Errorf("mouse_stick = left: Mouse on %+v", it.Chips)
	}
	if it, _ := legendItem(got, "Move"); it.Chips[1].Icon != iconRStick {
		t.Errorf("mouse_stick = left: Move on %+v", it.Chips)
	}
	if it, _ := legendItem(got, "L Click"); it.Chips[1].Label != "LSB" {
		t.Errorf("mouse_stick = left: Left click on %+v", it.Chips)
	}
	if it, _ := legendItem(got, "Caps Lock"); it.Chips[0].Label != "RSB" {
		t.Errorf("mouse_stick = left: Caps Lock on %+v", it.Chips)
	}

	cfg = DefaultConfig()
	cfg.Mouse.Enabled = false
	got = BuildLegend(cfg, "pad", x, false, bothSticks)
	for _, text := range []string{"Mouse", "L Click", "R Click"} {
		if _, ok := legendItem(got, text); ok {
			t.Errorf("mouse off: still lists %q", text)
		}
	}
}

// With the mouse off, a moved action shows in the legend (hints off) or on its key (hints on)
func TestLegendMouseOffFreedButtons(t *testing.T) {
	x := ControllerProfiles[ProfileXbox]
	cfg := DefaultConfig()
	cfg.Mouse.Enabled = false
	cfg.Gamepad.Buttons.Enter, cfg.Gamepad.Buttons.Space = "rb", "r3"
	got := BuildLegend(cfg, "off", x, false, bothSticks)
	if it, _ := legendItem(got, "Enter"); len(it.Chips) != 1 || it.Chips[0].Label != "RB" {
		t.Errorf("enter = rb: Enter on %+v", it.Chips)
	}
	if it, _ := legendItem(got, "Space"); len(it.Chips) != 1 || it.Chips[0].Label != "RSB" {
		t.Errorf("space = r3: Space on %+v", it.Chips)
	}
	badges := BuildKeyBadges(cfg.Gamepad, "pad", x)
	if badges[KEY_ENTER].Label != "RB" || badges[KEY_SPACE].Label != "RSB" {
		t.Errorf("badges: enter %+v, space %+v; want RB, RSB", badges[KEY_ENTER], badges[KEY_SPACE])
	}
}

// The toggle combo is listed as places pressed together, in the pad's names.
func TestLegendCombo(t *testing.T) {
	cfg := DefaultConfig()
	if _, ok := legendItem(BuildLegend(cfg, "pad", ControllerProfiles[ProfileXbox], false, bothSticks), "On/Off"); ok {
		t.Error("no toggle_combo: On/Off listed")
	}
	cfg.Gamepad.ToggleCombo = "select+start"
	cfg.Gamepad.SwapXY = "true"
	it, ok := legendItem(BuildLegend(cfg, "pad", ControllerProfiles[ProfileXbox360], false, bothSticks), "On/Off")
	want := []KeyBadge{{Label: "Back", Icon: "⇿"}, {Label: "Start", Icon: "⇸"}}
	if !ok || !it.Combo || !reflect.DeepEqual(it.Chips, want) {
		t.Errorf("select+start: %+v (listed %v), want a combo of %+v", it, ok, want)
	}
	cfg.Gamepad.ToggleCombo = "guide+up"
	it, _ = legendItem(BuildLegend(cfg, "generic", ControllerProfiles[ProfilePlayStation], false, bothSticks), "On/Off")
	want = []KeyBadge{{Label: "Guide"}, {Label: "↑", Icon: "↟"}}
	if !reflect.DeepEqual(it.Chips, want) {
		t.Errorf("guide+up, generic: %+v, want %+v", it.Chips, want)
	}
	// a combo the config check refuses is not listed
	for _, bad := range []string{"select", "foo+bar", "up+dpad_up", "a+b+x+y+lb"} {
		cfg.Gamepad.ToggleCombo = bad
		if it, ok := legendItem(BuildLegend(cfg, "pad", ControllerProfiles[ProfileXbox], false, bothSticks), "On/Off"); ok {
			t.Errorf("toggle_combo = %q: listed as %+v", bad, it)
		}
	}
	cfg.Gamepad.ToggleCombo = "select+start"
	for _, it := range BuildLegend(cfg, "pad", ControllerProfiles[ProfileXbox], false, bothSticks) {
		if it.Combo != (it.Text == "On/Off") {
			t.Errorf("%q: Combo = %v", it.Text, it.Combo)
		}
	}
}

// swap_xy and swap_ab change what the driver reports, not the places the legend names
func TestLegendIgnoresSwaps(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.ToggleCombo = "a+x"
	want := BuildLegend(cfg, "pad", ControllerProfiles[ProfileXbox], false, bothSticks)
	cfg.Gamepad.SwapXY, cfg.Gamepad.SwapAB = "true", "true"
	got := BuildLegend(cfg, "pad", ControllerProfiles[ProfileXbox], false, bothSticks)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("with swap_xy and swap_ab:\n got %+v\nwant %+v", got, want)
	}
	if it, _ := legendItem(got, "On/Off"); it.Chips[0].Label != "A" || it.Chips[1].Label != "X" {
		t.Errorf("a+x with swaps: %+v, want A and X", it.Chips)
	}
}

// fixed sizes: a chip 10 px, text 5 px a letter, gaps 2, 3, 8
var testMeasure = legendMeasure{
	chip:    func(KeyBadge) int32 { return 10 },
	text:    func(s string) int32 { return 5 * runes(s) },
	chipGap: 2, textGap: 3, itemGap: 8,
}

// Items spread into a line's spare room, evenly with the sides, up to maxGap;
// two lines share the gap the longer one allows; a full line keeps its gap
func TestLegendSpread(t *testing.T) {
	m := testMeasure
	m.maxGap = 40
	it := LegendItem{Chips: []KeyBadge{{}}, Text: "Type"} // 33 wide
	three, two := []LegendItem{it, it, it}, []LegendItem{it, it}
	for _, tc := range []struct {
		name  string
		lines [][]LegendItem
		maxW  int32
		want  int32
	}{
		{"room", [][]LegendItem{three}, 115 + 40, 18}, // 40 spare: 10 in each gap and side
		{"capped", [][]LegendItem{three}, 1000, 40},
		{"full", [][]LegendItem{three}, 115, 8},
		{"too wide", [][]LegendItem{three}, 100, 8},
		{"longer line last", [][]LegendItem{two, three}, 115 + 40, 18},
		{"longer line first", [][]LegendItem{three, two}, 115 + 40, 18},
		{"one item", [][]LegendItem{{it}}, 100, 40},
		{"none", nil, 100, 40},
	} {
		got := m.spread(tc.lines, tc.maxW)
		if got.itemGap != tc.want {
			t.Errorf("%s: gap %d, want %d", tc.name, got.itemGap, tc.want)
		}
		if got.textGap != m.textGap || got.chipGap != m.chipGap {
			t.Errorf("%s: the gaps inside an item changed", tc.name)
		}
		for _, line := range tc.lines {
			if w := lineWidth(line, tc.maxW, m); w <= tc.maxW && lineWidth(line, tc.maxW, got) > tc.maxW {
				t.Errorf("%s: a line that fit is %d wide of %d", tc.name, lineWidth(line, tc.maxW, got), tc.maxW)
			}
		}
	}
	if testMeasure.spread([][]LegendItem{three}, 1000).itemGap != testMeasure.itemGap {
		t.Error("a cap under the gap made it smaller")
	}
}

func TestLegendWidth(t *testing.T) {
	one := LegendItem{Chips: []KeyBadge{{}}, Text: "Type"}           // 10 + 3 + 20
	two := LegendItem{Chips: []KeyBadge{{}, {}}, Text: "Choose key"} // 10 + 2 + 10 + 3 + 50
	none := LegendItem{Text: "x"}                                    // 3 + 5
	for it, want := range map[*LegendItem]int32{&one: 33, &two: 75, &none: 8} {
		if got := testMeasure.width(*it); got != want {
			t.Errorf("%+v: width %d, want %d", *it, got, want)
		}
	}
}

func TestWrapLegend(t *testing.T) {
	it := func(text string) LegendItem { return LegendItem{Chips: []KeyBadge{{}}, Text: text} }
	a, b, c3 := it("aa"), it("bb"), it("cc") // 23 each
	wide := it("a very long description")    // 13 + 110
	cases := []struct {
		name  string
		items []LegendItem
		maxW  int32
		want  [][]LegendItem
	}{
		{"empty", nil, 100, nil},
		{"one line", []LegendItem{a, b, c3}, 100, [][]LegendItem{{a, b, c3}}},
		{"exact fit", []LegendItem{a, b}, 54, [][]LegendItem{{a, b}}},
		{"one over", []LegendItem{a, b}, 53, [][]LegendItem{{a}, {b}}},
		{"two lines", []LegendItem{a, b, c3}, 60, [][]LegendItem{{a, b}, {c3}}},
		{"gaps count", []LegendItem{a, b, c3}, 80, [][]LegendItem{{a, b}, {c3}}}, // 23+8+23+8+23 = 85
		{"too wide alone", []LegendItem{a, wide, b}, 60, [][]LegendItem{{a}, {wide}, {b}}},
		{"too wide first", []LegendItem{wide, a}, 60, [][]LegendItem{{wide}, {a}}},
	}
	for _, tc := range cases {
		if got := wrapLegend(tc.items, tc.maxW, testMeasure); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %d lines %+v, want %+v", tc.name, len(got), got, tc.want)
		}
	}
}

// Reserved lines are the most any profile needs, as text names differ in width
func TestLegendLines(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.ToggleCombo = "select+start"
	m := testMeasure
	m.chip = func(b KeyBadge) int32 {
		if b.Label == "Options" {
			return 140
		}
		return 6 * runes(b.Label)
	}
	const maxW = 550
	most, least := 0, 1<<30
	for _, p := range ControllerProfiles {
		lines, _ := layoutLegend(BuildLegend(cfg, "text", p, false, bothSticks), maxW, m)
		n := len(lines)
		most, least = max(most, n), min(least, n)
	}
	if most == least {
		t.Fatalf("every profile needs %d lines at %d px: the case does not tell max from any one", most, maxW)
	}
	if got := legendLines(cfg, "text", false, maxW, m); got != most {
		t.Errorf("reserved %d lines, want %d (the most of any profile)", got, most)
	}
	if got := legendLines(cfg, "text", false, 100000, m); got != 1 {
		t.Errorf("wide window: %d lines, want 1", got)
	}
}

// An item too wide for the window shows its buttons only
func TestLineWidth(t *testing.T) {
	a := LegendItem{Chips: []KeyBadge{{}}, Text: "aa"}        // 23
	wide := LegendItem{Chips: []KeyBadge{{}, {}}, Text: "xx"} // 35, 22 without the text
	cases := []struct {
		line []LegendItem
		maxW int32
		want int32
	}{
		{nil, 100, 0},
		{[]LegendItem{a}, 100, 23},
		{[]LegendItem{a, a}, 100, 54},
		{[]LegendItem{wide}, 30, 22},
		{[]LegendItem{wide}, 35, 35},
	}
	for _, tc := range cases {
		if got := lineWidth(tc.line, tc.maxW, testMeasure); got != tc.want {
			t.Errorf("%+v at %d: %d, want %d", tc.line, tc.maxW, got, tc.want)
		}
	}
}

// legend = false keeps no lines; no font is needed to say so.
func TestLegendSpaceOff(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Theme.Legend = false
	if n, h := (fonts{}).legendSpace(cfg, false, 1000, 60, 4); n != 0 || h != 0 {
		t.Errorf("legend off: %d lines, %d px, want none", n, h)
	}
}

func TestTooWide(t *testing.T) {
	it := LegendItem{Chips: []KeyBadge{{}}, Text: "aa"} // 23
	if tooWide(it, 23, testMeasure) || !tooWide(it, 22, testMeasure) {
		t.Error("an item 23 px wide: want it to fit 23 px and not 22")
	}
}

// Gaps shrink only when that saves a line, never below the + or /
func TestFitMeasure(t *testing.T) {
	wide := testMeasure
	wide.chipGap, wide.sep = 12, 10
	two := LegendItem{Chips: []KeyBadge{{}, {}}, Text: "aa"} // 45, 42 squeezed: 98 and 88 a line
	if got := fitMeasure([]LegendItem{two, two}, 88, wide).chipGap; got != 10 {
		t.Errorf("squeezed button gap %d px, want the separator's 10", got)
	}
	it := LegendItem{Chips: []KeyBadge{{}}, Text: "aa"} // 23, 22 squeezed
	items := []LegendItem{it, it, it}                   // 85 on one line, 74 squeezed
	sq := testMeasure
	sq.itemGap, sq.textGap, sq.chipGap = 4, 2, 1
	gaps := func(m legendMeasure) [3]int32 { return [3]int32{m.chipGap, m.textGap, m.itemGap} }
	for _, c := range []struct {
		name string
		maxW int32
		want legendMeasure
	}{
		{"fits as is", 85, testMeasure},
		{"fits squeezed", 74, sq},
		{"wraps either way", 73, testMeasure},
	} {
		if got := fitMeasure(items, c.maxW, testMeasure); gaps(got) != gaps(c.want) {
			t.Errorf("%s: gaps %v, want %v", c.name, gaps(got), gaps(c.want))
		}
	}
}

// Reserved lines count the squeezed gaps
func TestLegendLinesSqueeze(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.ToggleCombo = "select+start"
	sq := testMeasure
	sq.itemGap, sq.textGap, sq.chipGap = 4, 2, 1
	var maxW, full int32
	for _, p := range ControllerProfiles {
		items := BuildLegend(cfg, "pad", p, false, bothSticks)
		maxW = max(maxW, lineWidth(items, 1<<30, sq))
		full = max(full, lineWidth(items, 1<<30, testMeasure))
	}
	if full <= maxW {
		t.Fatalf("full gaps %d px, squeezed %d: the case does not need the squeeze", full, maxW)
	}
	if got := legendLines(cfg, "pad", false, maxW, testMeasure); got != 1 {
		t.Errorf("%d px: %d lines, want 1 with squeezed gaps", maxW, got)
	}
}

// Stick chips share no name with each other or a button
func TestLegendStickNamesDistinct(t *testing.T) {
	for _, stick := range []string{"right", "left"} {
		for _, mouse := range []bool{true, false} {
			for _, combo := range []string{"select+start", "l3+r3"} {
				cfg := DefaultConfig()
				cfg.Gamepad.ToggleCombo = combo
				cfg.Gamepad.MouseStick = stick
				cfg.Mouse.Enabled = mouse
				if combo == "l3+r3" {
					cfg.Gamepad.Buttons.Press = "l3"
				}
				for _, hints := range []string{"pad", "pad_color", "generic", "text", "off"} {
					for id, p := range ControllerProfiles {
						name := fmt.Sprintf("%s %s mouse_stick=%s mouse=%v %s", hints, id, stick, mouse, combo)
						items := BuildLegend(cfg, hints, p, false, bothSticks)
						move, ok := legendItem(items, "Move")
						if !ok || len(move.Chips) != 2 {
							t.Fatalf("%s: Move is %+v", name, move)
						}
						sticks := map[string]bool{move.Chips[1].Label: true}
						if m, ok := legendItem(items, "Mouse"); ok != mouse {
							t.Fatalf("%s: Mouse listed %v", name, ok)
						} else if ok {
							if sticks[m.Chips[0].Label] {
								t.Errorf("%s: both sticks are %q", name, m.Chips[0].Label)
							}
							sticks[m.Chips[0].Label] = true
						}
						for _, it := range items {
							for _, ch := range it.Chips {
								if sticks[ch.Label] && it.Text != "Move" && it.Text != "Mouse" {
									t.Errorf("%s: %q is a stick and a button on %q", name, ch.Label, it.Text)
								}
							}
						}
					}
				}
			}
		}
	}
}

// A stick move and a stick click never look alike, in any profile or hint mode: moves are
// LS and RS with the stick icons; clicks are L3 and R3 where the pad prints that
// (PlayStation, 8BitDo), else LSB and RSB, with a click icon.
func TestStickMoveVsClick(t *testing.T) {
	clicks := map[string][2]string{
		ProfileXbox: {"LSB", "RSB"}, ProfileXbox360: {"LSB", "RSB"}, ProfileNintendo: {"LSB", "RSB"},
		ProfileGeneric: {"LSB", "RSB"}, Profile8BitDo: {"L3", "R3"},
		ProfilePlayStation: {"L3", "R3"}, ProfilePS4: {"L3", "R3"}, ProfilePS3: {"L3", "R3"},
	}
	ring := map[string]bool{ProfilePlayStation: true, ProfilePS4: true, ProfilePS3: true}
	if len(clicks) != len(ControllerProfiles) {
		t.Fatalf("%d profiles, %d in this test", len(ControllerProfiles), len(clicks))
	}
	for id, want := range clicks {
		for _, hints := range []string{"pad", "pad_color", "generic", "text", "off"} {
			cfg := DefaultConfig()
			cfg.Theme.KeyHints = hints
			items := BuildLegend(cfg, hints, ControllerProfiles[id], false, bothSticks)
			move, _ := legendItem(items, "Move")
			mouse, _ := legendItem(items, "Mouse")
			click, _ := legendItem(items, "L Click")
			if len(move.Chips) != 2 || len(mouse.Chips) != 1 || len(click.Chips) != 2 {
				t.Fatalf("%s %s: Move %+v, Mouse %+v, Left click %+v", id, hints, move.Chips, mouse.Chips, click.Chips)
			}
			ls, rs, rsb := move.Chips[1], mouse.Chips[0], click.Chips[1]
			if ls.Label != "LS" || rs.Label != "RS" {
				t.Errorf("%s %s: moves %q %q, want LS RS", id, hints, ls.Label, rs.Label)
			}
			// the generic mode draws every pad as the generic profile
			wantR := want[1]
			if hints == "generic" {
				wantR = clicks[ProfileGeneric][1]
			}
			if rsb.Label != wantR {
				t.Errorf("%s %s: right stick click %q, want %q", id, hints, rsb.Label, wantR)
			}
			if hints == "text" {
				if ls.Icon != "" || rsb.Icon != "" {
					t.Errorf("%s text: icons %q %q, want names only", id, ls.Icon, rsb.Icon)
				}
				continue
			}
			wantIcon := "\u21bb"
			if ring[id] && hints != "generic" {
				wantIcon = "\u21f0"
			}
			if ls.Icon != iconLStick || rs.Icon != iconRStick || rsb.Icon != wantIcon {
				t.Errorf("%s %s: icons move %q %q, click %q; want %q %q, %q", id, hints, ls.Icon, rs.Icon, rsb.Icon,
					iconLStick, iconRStick, wantIcon)
			}
			// Caps Lock is the left click: on its key, or in the legend with hints off
			var caps KeyBadge
			switch hints {
			case "off":
				it, _ := legendItem(items, "Caps Lock")
				caps = it.Chips[0]
			case "generic":
				// the generic mode draws glyphs on keys, not badges: the click glyph, not a stick's
				if g := BuildKeyHints(cfg.Gamepad, hints)[KEY_CAPSLOCK].Glyph; g != "↺" {
					t.Errorf("%s generic: Caps Lock glyph %q, want the left stick click", id, g)
				}
				continue
			default:
				caps = BuildKeyBadges(cfg.Gamepad, hints, ControllerProfiles[id])[KEY_CAPSLOCK]
			}
			if caps.Label != want[0] || caps.Label == ls.Label {
				t.Errorf("%s %s: Caps Lock (left stick click) %q, want %q", id, hints, caps.Label, want[0])
			}
			wantL := "\u21ba"
			if ring[id] {
				wantL = "\u21ef"
			}
			if caps.Icon != wantL {
				t.Errorf("%s %s: Caps Lock icon %q, want %q", id, hints, caps.Icon, wantL)
			}
			// A combo on the stick clicks names and draws them as clicks too
			cfg.Gamepad.ToggleCombo = "l3+r3"
			combo, _ := legendItem(BuildLegend(cfg, hints, ControllerProfiles[id], false, bothSticks), textOnOff)
			if len(combo.Chips) != 2 || combo.Chips[0] != (KeyBadge{Label: want[0], Icon: wantL}) ||
				combo.Chips[1] != (KeyBadge{Label: want[1], Icon: wantIcon}) {
				t.Errorf("%s %s: l3+r3 combo %+v, want %s %s as clicks", id, hints, combo.Chips, want[0], want[1])
			}
		}
	}
}

// With text hints, LSB and RSB (wider than LS and RS) still leave the legend only the items
// it may drop on the smallest keys
func TestStickClickNamesFit(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Theme.Legend = true
	cfg.Theme.KeyHints = "text"
	cfg.Gamepad.ToggleCombo = "select+start"
	const pad = 4
	for unit := int32(20); unit <= 30; unit++ {
		f := openTestFonts(t, unit)
		width, _ := CalcWindowSize(LayoutQWERTY, unit, pad, 20)
		for id, p := range ControllerProfiles {
			items := BuildLegend(cfg, "text", p, false, bothSticks)
			for _, text := range legendCut(items, width-2*pad, f.legendMeasure(unit)) {
				if !slices.Contains(legendDropOrder, text) {
					t.Errorf("unit %d, %s: the legend cuts %q, want only %q", unit, id, text, legendDropOrder)
				}
			}
		}
	}
}

// Past two lines the legend drops Flip view, then On/Off, and never shows a third
func TestLegendCut(t *testing.T) {
	m := legendMeasure{
		chip: func(KeyBadge) int32 { return 0 },
		text: func(string) int32 { return 100 }, // one item fills a line
	}
	it := func(text string) LegendItem { return LegendItem{Text: text} }
	if cut := legendCut([]LegendItem{it("Type"), it(textFlip)}, 100, m); len(cut) != 0 {
		t.Errorf("two items on two lines: cut %v, want none", cut)
	}
	items := []LegendItem{it("Type"), it("Move"), it("Close"), it(textFlip), it(textOnOff)}
	if cut := legendCut(items, 100, m); !slices.Equal(cut, []string{"Move", textFlip, textOnOff}) {
		t.Errorf("five items: cut %v, want Move, Flip and On/Off, never Close", cut)
	}
	three := []LegendItem{it("Type"), it("Move"), it(textFlip)}
	if cut := legendCut(three, 100, m); !slices.Equal(cut, []string{textFlip}) {
		t.Errorf("three items: cut %v, want Flip view alone", cut)
	}
	if cut := legendCut(nil, 100, m); len(cut) != 0 {
		t.Errorf("no legend: cut %v", cut)
	}
}

// However narrow, the legend keeps the ways out while they fit its two lines
func TestLegendKeepsWaysOut(t *testing.T) {
	m := legendMeasure{
		chip: func(KeyBadge) int32 { return 0 },
		text: func(string) int32 { return 100 }, // one item fills a line
	}
	for _, daemon := range []bool{false, true} {
		items := BuildLegend(DefaultConfig(), "pad", ControllerProfiles[ProfileXbox], daemon, bothSticks)
		lines, _ := layoutLegend(items, 100, m)
		if len(lines) != 2 || lines[0][0].Text != closeText(daemon) || lines[1][0].Text != "Mouse Mode" {
			t.Errorf("daemon %v: %+v, want the close button's two items", daemon, lines)
		}
	}
}

// A hold's clock takes its width and its gap
func TestLegendClockWidth(t *testing.T) {
	m := legendMeasure{chip: func(KeyBadge) int32 { return 10 }, text: func(string) int32 { return 20 }, clock: 9, clockGap: 2, textGap: 3}
	it := LegendItem{Chips: []KeyBadge{{}}, Text: "x"}
	if m.width(it) != 33 {
		t.Errorf("no clock: %d, want 33", m.width(it))
	}
	it.Clock = true
	if m.width(it) != 44 {
		t.Errorf("clock: %d, want 44", m.width(it))
	}
}

func TestLegendCap(t *testing.T) {
	m := legendMeasure{
		chip: func(KeyBadge) int32 { return 0 },
		text: func(string) int32 { return 100 }, // one item fills a line
	}
	it := func(text string) LegendItem { return LegendItem{Text: text} }
	tests := []struct {
		name  string
		items []LegendItem
		want  [][]string
	}{
		{"two lines keep all", []LegendItem{it("Type"), it(textFlip)},
			[][]string{{"Type"}, {textFlip}}},
		{"Flip view goes first", []LegendItem{it("Type"), it(textFlip), it(textOnOff)},
			[][]string{{"Type"}, {textOnOff}}},
		{"then On/Off", []LegendItem{it("Type"), it("Move"), it(textFlip), it(textOnOff)},
			[][]string{{"Type"}, {"Move"}}},
		{"On/Off goes without Flip view", []LegendItem{it("Type"), it("Move"), it(textOnOff)},
			[][]string{{"Type"}, {"Move"}}},
		{"never a third line", []LegendItem{it("Type"), it("Move"), it("Close"), it(textFlip), it(textOnOff)},
			[][]string{{"Type"}, {"Close"}}},
	}
	for _, tc := range tests {
		lines, _ := layoutLegend(tc.items, 100, m)
		var got [][]string
		for _, line := range lines {
			var texts []string
			for _, x := range line {
				texts = append(texts, x.Text)
			}
			got = append(got, texts)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// The gaps are picked again after a drop: Flip and Move fit one line squeezed; without Flip nothing needs it
	wide := legendMeasure{
		chip:    func(KeyBadge) int32 { return 0 },
		text:    func(s string) int32 { return map[string]int32{textFlip: 45, "Move": 45}[s] },
		itemGap: 12,
	}
	short := wide.text
	wide.text = func(s string) int32 {
		if w := short(s); w > 0 {
			return w
		}
		return 100 // a line of its own
	}
	lines, fm := layoutLegend([]LegendItem{it("A"), it(textFlip), it("Move"), it(textOnOff)}, 100, wide)
	if len(lines) != 2 || fm.itemGap != wide.itemGap {
		t.Errorf("after a drop: %d lines, item gap %d; want 2 lines, gap %d", len(lines), fm.itemGap, wide.itemGap)
	}
	// the drop leaves the caller's items alone
	items := []LegendItem{it("Type"), it(textFlip), it(textOnOff)}
	layoutLegend(items, 100, m)
	if items[1].Text != textFlip {
		t.Errorf("layoutLegend changed its items: %+v", items)
	}
}

// Reserved lines follow the cap: a window needing three keeps two
func TestLegendLinesCapped(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.ToggleCombo = "select+start"
	cfg.Theme.KeyHints = "off"
	for _, w := range []int32{60, 120, 200, 300} {
		if got := legendLines(cfg, "off", false, w, testMeasure); got != legendMaxLines {
			t.Errorf("%d px: %d lines, want %d", w, got, legendMaxLines)
		}
	}
}

// A stick the pad lacks leaves the legend with its click
func TestLegendStickless(t *testing.T) {
	x := ControllerProfiles[ProfileXbox]
	texts := func(items []LegendItem) map[string][]string {
		out := map[string][]string{}
		for _, it := range items {
			for _, c := range it.Chips {
				out[it.Text] = append(out[it.Text], c.Label)
			}
		}
		return out
	}
	for _, tc := range []struct {
		name        string
		stick       string
		sticks      padSticks
		move, click []string
		mouse, caps bool
	}{
		{"both", "right", bothSticks, []string{"D-pad", "LS"}, []string{"RB", "RSB"}, true, true},
		{"none", "right", padSticks{}, []string{"D-pad"}, []string{"RB"}, false, false},
		{"left only", "right", padSticks{left: true}, []string{"D-pad", "LS"}, []string{"RB"}, false, true},
		{"right only", "right", padSticks{right: true}, []string{"D-pad"}, []string{"RB", "RSB"}, true, false},
		{"left only, mouse left", "left", padSticks{left: true}, []string{"D-pad"}, []string{"RB", "LSB"}, true, false},
		{"right only, mouse left", "left", padSticks{right: true}, []string{"D-pad", "RS"}, []string{"RB"}, false, true},
	} {
		cfg := DefaultConfig()
		cfg.Gamepad.MouseStick = tc.stick
		got := texts(BuildLegend(cfg, "off", x, false, tc.sticks))
		if !reflect.DeepEqual(got["Move"], tc.move) || !reflect.DeepEqual(got["L Click"], tc.click) {
			t.Errorf("%s: Move %q, Left click %q; want %q, %q", tc.name, got["Move"], got["L Click"], tc.move, tc.click)
		}
		if _, ok := got["Mouse"]; ok != tc.mouse {
			t.Errorf("%s: Mouse listed %v, want %v", tc.name, ok, tc.mouse)
		}
		if _, ok := got["Caps Lock"]; ok != tc.caps {
			t.Errorf("%s: Caps Lock listed %v, want %v", tc.name, ok, tc.caps)
		}
		if got["R Click"] == nil {
			t.Errorf("%s: Right click gone", tc.name)
		}
		// same in the other styles and in daemon mode, where keys show Caps Lock
		for _, hints := range []string{"pad", "pad_color", "generic", "text"} {
			got := texts(BuildLegend(cfg, hints, x, true, tc.sticks))
			if _, ok := got["Mouse"]; ok != tc.mouse || len(got["Move"]) != len(tc.move) ||
				len(got["L Click"]) != len(tc.click) {
				t.Errorf("%s, %s: %v", tc.name, hints, got)
			}
		}
	}
}

// Reserved lines count both sticks, whatever the pad has
func TestLegendLinesCountSticks(t *testing.T) {
	cfg := DefaultConfig()
	x := ControllerProfiles[ProfileXbox]
	count := func(st padSticks, w int32) int {
		lines, _ := layoutLegend(BuildLegend(cfg, "pad", x, false, st), w, testMeasure)
		return len(lines)
	}
	found := false
	for w := int32(60); w <= 600; w += 10 {
		if count(padSticks{}, w) < count(bothSticks, w) {
			found = true
			if got := legendLines(cfg, "pad", false, w, testMeasure); got < count(bothSticks, w) {
				t.Errorf("%d px: %d lines kept, a pad with sticks needs %d", w, got, count(bothSticks, w))
			}
		}
	}
	if !found {
		t.Fatal("no width where the sticks take a line: the case shows nothing")
	}
}
