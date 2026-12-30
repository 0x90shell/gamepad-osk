package main

import "slices"

// LegendItem is one legend entry, the buttons then what they do.
type LegendItem struct {
	Chips []KeyBadge
	Combo bool // + between buttons; else /
	Clock bool // a clock after the buttons: hold them
	Text  string
}

// Stick and d-pad icons, same for every pad
const (
	iconLStick = "⇋"
	iconRStick = "⇌"
	iconDpad   = "⇎"
	textDpad   = "✛"
	textUpDown = "▲▼"
)

// Items dropped first when the legend needs more than legendMaxLines
const (
	textFlip       = "Flip" // the settings row says Flip View
	textLClick     = "L Click"
	textRClick     = "R Click"
	textOnOff      = "On/Off"
	legendMaxLines = 2
)

var legendDropOrder = []string{textFlip, textOnOff, textRClick, textLClick} // never the ways out

// A pad without a stick has no click on it either
type padSticks struct{ left, right bool }

var bothSticks = padSticks{true, true}

// Style and profile for legend chips: as on the keys, or pad if they show none
func chipStyle(hints string, p ControllerProfile) (string, ControllerProfile) {
	switch hints {
	case "off":
		return "pad", p
	case "generic":
		// the generic glyphs: pad style in the generic profile
		return "pad", ControllerProfiles[ProfileGeneric]
	}
	return hints, p
}

// BuildLegend lists typing, then mouse, then show and hide, the close button last.
// Actions a key already shows are left out unless hints is off.
func BuildLegend(cfg Config, hints string, p ControllerProfile, daemon bool, sticks padSticks) []LegendItem {
	keysShow := hints != "off"
	hints, p = chipStyle(hints, p)
	g := cfg.Gamepad
	table := padTable(g)
	chip := func(button string) KeyBadge { return buttonBadge(button, hints, p, table) }
	stick := func(icon, label string) KeyBadge {
		if hints == "text" {
			return KeyBadge{Label: label}
		}
		return KeyBadge{Label: label, Icon: icon}
	}
	var items []LegendItem
	// add skips empty buttons. The config refuses a button on two actions,
	// so no button is listed twice.
	add := func(text string, buttons ...string) {
		var chips []KeyBadge
		for _, b := range buttons {
			if _, ok := table[b]; ok {
				chips = append(chips, chip(b))
			}
		}
		if len(chips) > 0 {
			items = append(items, LegendItem{Chips: chips, Text: text})
		}
	}

	// Moves are LS and RS on every pad; no profile gives those names to a click
	mouseStick := stick(iconRStick, "RS")
	navStick := stick(iconLStick, "LS")
	mouseClick, navClick := "r3", "l3"
	mouseHas, navHas := sticks.right, sticks.left
	if g.MouseStick == "left" {
		mouseStick, navStick = navStick, mouseStick
		mouseClick, navClick = navClick, mouseClick
		mouseHas, navHas = navHas, mouseHas
	}
	if !mouseHas {
		mouseClick = ""
	}

	add("Type", g.Buttons.Press)
	if !keysShow {
		add("Delete", g.Buttons.Backspace)
		add("Space", g.Buttons.Space)
		add("Enter", g.Buttons.Enter)
		add("Shift (Hold)", g.Buttons.Shift)
		if navHas {
			add("Caps Lock", navClick)
		}
	}
	dpad := stick(iconDpad, "D-pad")
	if hints == "text" {
		dpad.Label = textDpad
	}
	move := []KeyBadge{dpad}
	if navHas {
		move = append(move, navStick)
	}
	items = append(items, LegendItem{Chips: move, Text: "Move"})
	if cfg.Mouse.Enabled {
		if mouseHas {
			items = append(items, LegendItem{Chips: []KeyBadge{mouseStick}, Text: "Mouse"})
		}
		add(textLClick, g.Buttons.LeftClick, mouseClick)
		add(textRClick, g.Buttons.RightClick)
	}
	add(textFlip, g.Buttons.PositionToggle)
	if combo, err := parseComboString(g.ToggleCombo); err == nil && combo != nil {
		var chips []KeyBadge
		for _, cb := range combo {
			// Combos may use the d-pad and guide, which padTable lacks, so no table check
			chips = append(chips, buttonBadge(cb.Name, hints, p, table))
		}
		items = append(items, LegendItem{Chips: chips, Combo: true, Text: textOnOff})
	}
	add(closeText(daemon), g.Buttons.Close)
	if _, ok := table[g.Buttons.Close]; ok && cfg.Mouse.Enabled {
		items = append(items, LegendItem{Chips: []KeyBadge{chip(g.Buttons.Close)}, Clock: true, Text: "Mouse Mode"})
	}
	return items
}

// BuildMouseLegend lists what the buttons do in mouse mode, most needed first and
// the way back last, as in the legend: the strip drops items from the end but that one.
// The clicks on A and X, Back, Forward and Middle come from the mode's own table,
// so a button whose place carries another action is left out.
func BuildMouseLegend(cfg Config, hints string, p ControllerProfile, sticks padSticks) []LegendItem {
	hints, p = chipStyle(hints, p)
	g := cfg.Gamepad
	table := padTable(g)
	mode := BuildMouseModeMap(g)
	chip := func(button string) KeyBadge { return buttonBadge(button, hints, p, table) }
	var items []LegendItem
	add := func(text string, buttons ...string) {
		var chips []KeyBadge
		for _, b := range buttons {
			if _, ok := table[b]; !ok {
				continue
			}
			chips = append(chips, chip(b))
		}
		if len(chips) > 0 {
			items = append(items, LegendItem{Chips: chips, Text: text})
		}
	}
	// does says whether the mode's table gives the place the action
	does := func(place string, action ActionType) bool {
		info, ok := table[place]
		return ok && info.EvdevBtn != 0 && mode.BtnPress[info.EvdevBtn] == action
	}
	modeOnly := func(text, place string, action ActionType) {
		if does(place, action) {
			add(text, place)
		}
	}

	navStick, navIcon, navClick, mouseClick := "LS", iconLStick, "l3", "r3"
	navHas, mouseHas := sticks.left, sticks.right
	if g.MouseStick == "left" {
		navStick, navIcon, navClick, mouseClick = "RS", iconRStick, "r3", "l3"
		navHas, mouseHas = sticks.right, sticks.left
	}
	// clicks is the place's button, if it clicks, and the config's
	clicks := func(place, button string, action ActionType) []string {
		if button == place || !does(place, action) {
			return []string{button}
		}
		return []string{place, button}
	}
	left := clicks("a", g.Buttons.LeftClick, ActionLeftClick)
	if mouseHas {
		left = append(left, mouseClick)
	}

	add(textLClick, left...)
	add(textRClick, clicks("x", g.Buttons.RightClick, ActionRightClick)...)
	if navHas {
		scroll := KeyBadge{Label: navStick}
		if hints != "text" {
			scroll.Icon = navIcon
		}
		items = append(items, LegendItem{Chips: []KeyBadge{scroll}, Text: "Scroll"})
	}
	modeOnly("Back", "y", ActionBack)
	if _, ok := table[g.Buttons.Shift]; ok && does("y", ActionBack) {
		items = append(items, LegendItem{Chips: []KeyBadge{chip(g.Buttons.Shift), chip("y")}, Text: "Forward", Combo: true})
	}
	if navHas {
		modeOnly("Mid Click", navClick, ActionMiddleClick)
	}
	if _, ok := table[g.Buttons.Shift]; ok {
		dpad := KeyBadge{Label: textUpDown} // left and right stay arrow keys
		if hints != "text" {
			dpad.Icon = dpadUpDown
		}
		items = append(items, LegendItem{Chips: []KeyBadge{chip(g.Buttons.Shift), dpad}, Text: "Speed", Combo: true})
	}
	add("Keyboard", g.Buttons.Close)
	return items
}

// stripLine is the one strip line: items dropped from the end until they fit, but never the last
// one, the way back. It stays alone, as its buttons only, when nothing else fits.
func stripLine(items []LegendItem, maxW int32, m legendMeasure) ([]LegendItem, legendMeasure) {
	if len(items) == 0 {
		return nil, m
	}
	last := len(items) - 1
	for n := last; n >= 0; n-- {
		kept := append(slices.Clone(items[:n]), items[last])
		fm := fitMeasure(kept, maxW, m)
		if len(wrapLegend(kept, maxW, fm)) == 1 {
			return kept, fm
		}
	}
	return nil, m
}

type legendMeasure struct {
	chip    func(KeyBadge) int32
	text    func(string) int32
	chipGap int32 // between buttons of one item
	sep     int32 // chipGap never goes below it
	textGap int32 // between the last button and the text
	itemGap int32 // between items on a line
	maxGap  int32 // itemGap grows up to it when the lines have room

	clock, clockGap int32 // a hold's clock, and the gap before it
}

func (m legendMeasure) width(it LegendItem) int32 {
	var w int32
	for i, c := range it.Chips {
		if i > 0 {
			w += m.chipGap
		}
		w += m.chip(c)
	}
	if it.Clock {
		w += m.clockGap + m.clock
	}
	return w + m.textGap + m.text(it.Text)
}

// wrapLegend splits items into lines of at most maxW. A wider item gets its own line.
func wrapLegend(items []LegendItem, maxW int32, m legendMeasure) [][]LegendItem {
	var lines [][]LegendItem
	var line []LegendItem
	var w int32
	for _, it := range items {
		iw := m.width(it)
		if len(line) > 0 && w+m.itemGap+iw > maxW {
			lines = append(lines, line)
			line, w = nil, 0
		}
		if len(line) > 0 {
			w += m.itemGap
		}
		line = append(line, it)
		w += iw
	}
	if len(line) > 0 {
		lines = append(lines, line)
	}
	return lines
}

// legendLines is the most lines any profile needs, so another pad never resizes the window
func legendLines(cfg Config, hints string, daemon bool, maxW int32, m legendMeasure) int {
	n := 0
	for _, p := range ControllerProfiles {
		lines, _ := layoutLegend(BuildLegend(cfg, hints, p, daemon, bothSticks), maxW, m)
		n = max(n, len(lines))
	}
	return n
}

// legendOneLine says whether every profile's legend fits one line, with squeezed gaps if squeeze
func legendOneLine(cfg Config, daemon bool, maxW int32, m legendMeasure, squeeze bool) bool {
	if squeeze {
		return legendLines(cfg, cfg.Theme.KeyHints, daemon, maxW, m) <= 1
	}
	for _, p := range ControllerProfiles {
		if len(wrapLegend(BuildLegend(cfg, cfg.Theme.KeyHints, p, daemon, bothSticks), maxW, m)) > 1 {
			return false
		}
	}
	return true
}

// layoutLegend wraps with the gaps fitMeasure picks, and returns them.
// Past legendMaxLines it drops items in legendDropOrder, then others from the end, the ways out last.
func layoutLegend(items []LegendItem, maxW int32, m legendMeasure) ([][]LegendItem, legendMeasure) {
	fm := fitMeasure(items, maxW, m)
	lines := wrapLegend(items, maxW, fm)
	for _, text := range legendDropOrder {
		if len(lines) <= legendMaxLines {
			break
		}
		items = slices.DeleteFunc(slices.Clone(items), func(it LegendItem) bool { return it.Text == text })
		fm = fitMeasure(items, maxW, m)
		lines = wrapLegend(items, maxW, fm)
	}
	// still too long: the items before the ways out go, from the end
	for out := waysOut(items); len(lines) > legendMaxLines && len(items) > out; {
		i := len(items) - out - 1
		items = slices.Delete(slices.Clone(items), i, i+1)
		fm = fitMeasure(items, maxW, m)
		lines = wrapLegend(items, maxW, fm)
	}
	return lines, fm
}

// waysOut is how many items at the end say how to close the keyboard or reach mouse mode
func waysOut(items []LegendItem) int {
	n := 0
	for n < len(items) {
		if it := items[len(items)-1-n]; !it.Clock && it.Text != closeText(true) && it.Text != closeText(false) {
			break
		}
		n++
	}
	return n
}

func legendCut(items []LegendItem, maxW int32, m legendMeasure) []string {
	lines, _ := layoutLegend(items, maxW, m)
	kept := make(map[string]bool)
	for _, line := range lines {
		for _, it := range line {
			kept[it.Text] = true
		}
	}
	var cut []string
	for _, it := range items {
		if !kept[it.Text] {
			cut = append(cut, it.Text)
		}
	}
	return cut
}

// fitMeasure is m, or m with smaller gaps when only those fit fewer lines
func fitMeasure(items []LegendItem, maxW int32, m legendMeasure) legendMeasure {
	n := len(wrapLegend(items, maxW, m))
	if n <= 1 {
		return m
	}
	sq := m
	sq.itemGap = max32(4, m.itemGap/2)
	sq.textGap = max32(2, m.textGap*2/3)
	sq.chipGap = max(m.sep, m.chipGap*2/3)
	if len(wrapLegend(items, maxW, sq)) < n {
		return sq
	}
	return m
}

// spread is m with itemGap grown into the room the lines leave: the longest line gets even
// gaps and sides, and the others the same gap.
func (m legendMeasure) spread(lines [][]LegendItem, maxW int32) legendMeasure {
	gap := max(m.itemGap, m.maxGap)
	for _, line := range lines {
		if n := int32(len(line)); n > 1 { //nolint:gosec // G115: a few items
			gap = min(gap, m.itemGap+max32(0, maxW-lineWidth(line, maxW, m))/(n+1))
		}
	}
	m.itemGap = gap
	return m
}

// lineWidth is one wrapped line's drawn width. A too-wide item shows buttons only.
func lineWidth(line []LegendItem, maxW int32, m legendMeasure) int32 {
	var w int32
	for i, it := range line {
		if i > 0 {
			w += m.itemGap
		}
		iw := m.width(it)
		if tooWide(it, maxW, m) {
			iw -= m.textGap + m.text(it.Text)
		}
		w += iw
	}
	return w
}

// tooWide reports width over maxW. Such an item is drawn without its text.
func tooWide(it LegendItem, maxW int32, m legendMeasure) bool {
	return m.width(it) > maxW
}
