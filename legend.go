package main

import "slices"

// LegendItem is one entry of the legend under the keys: the buttons, then
// what they do.
type LegendItem struct {
	Chips []KeyBadge
	Combo bool // pressed together: + between the chips; else any one of them: /
	Text  string
}

// Promptfont stick and d-pad icons, the same for every pad.
const (
	iconLStick = "⇱"
	iconRStick = "⇲"
	iconDpad   = "⇎"
	textDpad   = "✛" // the d-pad's name chip with key_hints = text
)

// Texts of the legend items that go first when the legend needs more than
// legendMaxLines: Flip view, then On/Off.
const (
	textFlip       = "Flip view"
	textOnOff      = "On/Off"
	legendMaxLines = 2
)

var legendDropOrder = []string{textFlip, textOnOff}

// padSticks says which sticks the pad has. A pad without a stick has no
// click on it either.
type padSticks struct{ left, right bool }

var bothSticks = padSticks{true, true}

// chipStyle is the style and profile the legend and the status bar hints
// draw buttons in: as on the keys, and as with pad when the keys show none.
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

// BuildLegend lists what the buttons do, typing first, then the mouse, then
// showing and hiding. Actions a key already shows (Backspace, Space, Enter,
// Shift, Caps) are left out unless hints is off. The buttons look as they do
// on the keys; with hints off, as with pad. daemon: close hides. A stick
// the pad lacks is left out, with its click.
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
	// add skips empty buttons. The config check already refuses a button on
	// two actions, stick clicks included, so no button is listed twice.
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

	// LS and RS, unless the pad gives those names to the stick clicks
	// (Xbox, Nintendo, 8BitDo): with key_hints = text, or without
	// Promptfont, a chip shows only its name
	stickName := func(click, short, long string) string {
		if p.Label(click) == short {
			return long
		}
		return short
	}
	mouseStick := stick(iconRStick, stickName("r3", "RS", "R stick"))
	navStick := stick(iconLStick, stickName("l3", "LS", "L stick"))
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
		add("Shift (hold)", g.Buttons.Shift)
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
	if daemon {
		add("Hide", g.Buttons.Close)
	} else {
		add("Close", g.Buttons.Close)
	}
	if cfg.Mouse.Enabled {
		if mouseHas {
			items = append(items, LegendItem{Chips: []KeyBadge{mouseStick}, Text: "Mouse"})
		}
		add("Left click", g.Buttons.LeftClick, mouseClick)
		add("Right click", g.Buttons.RightClick)
	}
	add(textFlip, g.Buttons.PositionToggle)
	if combo, err := parseComboString(g.ToggleCombo); err == nil && combo != nil {
		var chips []KeyBadge
		for _, cb := range combo {
			// combos name places, like the rest of the config, and may use
			// the d-pad and guide, which padTable lacks: no table check
			chips = append(chips, buttonBadge(cb.Name, hints, p, table))
		}
		items = append(items, LegendItem{Chips: chips, Combo: true, Text: textOnOff})
	}
	return items
}

// legendMeasure sizes legend parts in pixels.
type legendMeasure struct {
	chip    func(KeyBadge) int32 // one button
	text    func(string) int32
	chipGap int32 // between the buttons of one item (holds a + or a /)
	sep     int32 // the + or /: chipGap never squeezes below it
	textGap int32 // between the last button and the text
	itemGap int32 // between items on a line
}

// width is the width of one item.
func (m legendMeasure) width(it LegendItem) int32 {
	var w int32
	for i, c := range it.Chips {
		if i > 0 {
			w += m.chipGap
		}
		w += m.chip(c)
	}
	return w + m.textGap + m.text(it.Text)
}

// wrapLegend splits items into lines no wider than maxW, in order. An item
// wider than maxW gets a line of its own; the drawing shortens it.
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

// legendLines is the number of lines to reserve: the most any profile needs,
// so a pad of another family plugged in later never resizes the window.
func legendLines(cfg Config, hints string, daemon bool, maxW int32, m legendMeasure) int {
	n := 0
	for _, p := range ControllerProfiles {
		lines, _ := layoutLegend(BuildLegend(cfg, hints, p, daemon, bothSticks), maxW, m)
		n = max(n, len(lines))
	}
	return n
}

// layoutLegend wraps items into lines no wider than maxW, with the gaps
// fitMeasure picks, which it also returns: the reserved lines and the
// drawn ones come from here alike. Past legendMaxLines it drops items in
// legendDropOrder, then keeps the first legendMaxLines lines.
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
	return lines[:min(len(lines), legendMaxLines)], fm
}

// legendCut lists the texts of the items layoutLegend leaves out.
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

// fitMeasure is m, or m with smaller gaps when only those fit items on
// fewer lines: a tighter line reads better than a second one.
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

// lineWidth is the width of one wrapped line, as drawn: an item wider than
// maxW shows its buttons only.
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

// tooWide says whether it is wider than maxW: it is then drawn without its
// text.
func tooWide(it LegendItem, maxW int32, m legendMeasure) bool {
	return m.width(it) > maxW
}
