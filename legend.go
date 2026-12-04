package main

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

// BuildLegend lists what the buttons do, typing first, then the mouse, then
// showing and hiding. Actions a key already shows (Backspace, Space, Enter,
// Shift, Caps) are left out unless hints is off. The buttons look as they do
// on the keys; with hints off, as with pad. daemon: close hides.
func BuildLegend(cfg Config, hints string, p ControllerProfile, daemon bool) []LegendItem {
	keysShow := hints != "off"
	switch hints {
	case "off":
		hints = "pad"
	case "generic":
		// the generic glyphs: pad style in the generic profile
		hints, p = "pad", ControllerProfiles[ProfileGeneric]
	}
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
	if g.MouseStick == "left" {
		mouseStick, navStick = navStick, mouseStick
		mouseClick, navClick = navClick, mouseClick
	}

	add("Type", g.Buttons.Press)
	if !keysShow {
		add("Delete", g.Buttons.Backspace)
		add("Space", g.Buttons.Space)
		add("Enter", g.Buttons.Enter)
		add("Shift (hold)", g.Buttons.Shift)
		add("Caps Lock", navClick)
	}
	dpad := stick(iconDpad, "D-pad")
	if hints == "text" {
		dpad.Label = textDpad
	}
	items = append(items, LegendItem{Chips: []KeyBadge{dpad, navStick}, Text: "Move"})
	if daemon {
		add("Hide", g.Buttons.Close)
	} else {
		add("Close", g.Buttons.Close)
	}
	if cfg.Mouse.Enabled {
		items = append(items, LegendItem{Chips: []KeyBadge{mouseStick}, Text: "Mouse"})
		add("Left click", g.Buttons.LeftClick, mouseClick)
		add("Right click", g.Buttons.RightClick)
	}
	add("Flip view", g.Buttons.PositionToggle)
	if combo, err := parseComboString(g.ToggleCombo); err == nil && combo != nil {
		var chips []KeyBadge
		for _, cb := range combo {
			// combos name places, like the rest of the config, and may use
			// the d-pad and guide, which padTable lacks: no table check
			chips = append(chips, buttonBadge(cb.Name, hints, p, table))
		}
		items = append(items, LegendItem{Chips: chips, Combo: true, Text: "On/Off"})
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
		lines, _ := layoutLegend(BuildLegend(cfg, hints, p, daemon), maxW, m)
		n = max(n, len(lines))
	}
	return n
}

// layoutLegend wraps items into lines no wider than maxW, with the gaps
// fitMeasure picks, which it also returns: the reserved lines and the
// drawn ones come from here alike.
func layoutLegend(items []LegendItem, maxW int32, m legendMeasure) ([][]LegendItem, legendMeasure) {
	m = fitMeasure(items, maxW, m)
	return wrapLegend(items, maxW, m), m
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
