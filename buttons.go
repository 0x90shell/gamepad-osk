package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
)

// ButtonInfo maps a config button name to evdev code and Promptfont glyph.
type ButtonInfo struct {
	EvdevBtn  uint16 // for EV_KEY buttons (BTN_*)
	EvdevAxis uint16 // for EV_ABS axes (ABS_Z, ABS_RZ), 0 if not axis-based
	IsAxis    bool
	Glyph     string // Promptfont Unicode character
}

// ComboButton describes one button in a toggle combo.
// A combo button is "satisfied" if any of its BtnCodes are held OR its axis matches.
type ComboButton struct {
	Name     string   // config name ("dpad_up", "lt", etc.)
	BtnCodes []uint16 // evdev button codes that satisfy this
	AxisCode uint16   // axis code (ABS_HAT0Y for dpad_up, ABS_Z for lt), 0 if none
	AxisVal  int32    // axis value that satisfies (-1 for dpad_up, 1 for dpad_down)
}

// isSwapXY says whether swap_xy is on. It trades the codes of x and y (xpad driver quirk).
func isSwapXY(cfg GamepadConfig) bool {
	return cfg.SwapXY == "true"
}

// isSwapAB says whether swap_ab is on. It trades the codes of a and b (Switch 2 Pro driver quirk).
func isSwapAB(cfg GamepadConfig) bool {
	return cfg.SwapAB == "true"
}

// buttonTable maps button names to evdev info, with x and y swapped when swapXY is set.
func buttonTable(swapXY bool) map[string]ButtonInfo {
	xBtn := uint16(BTN_WEST)
	yBtn := uint16(BTN_NORTH)
	if swapXY {
		xBtn, yBtn = yBtn, xBtn
	}
	return map[string]ButtonInfo{
		"a":      {EvdevBtn: BTN_SOUTH, Glyph: "\u21a7"},                                // face bottom
		"b":      {EvdevBtn: BTN_EAST, Glyph: "\u21a6"},                                 // face right
		"x":      {EvdevBtn: xBtn, Glyph: "\u21a4"},                                     // face left
		"y":      {EvdevBtn: yBtn, Glyph: "\u21a5"},                                     // face top
		"lb":     {EvdevBtn: BTN_TL, Glyph: "\u2198"},                                   // left shoulder
		"rb":     {EvdevBtn: BTN_TR, Glyph: "\u2199"},                                   // right shoulder
		"l3":     {EvdevBtn: BTN_THUMBL, Glyph: "\u21ba"},                               // left stick click
		"r3":     {EvdevBtn: BTN_THUMBR, Glyph: "\u21bb"},                               // right stick click
		"start":  {EvdevBtn: 0x13b, Glyph: "\u21f8"},                                    // BTN_START
		"select": {EvdevBtn: 0x13a, Glyph: "\u21f7"},                                    // BTN_SELECT
		"lt":     {EvdevBtn: BTN_TL2, EvdevAxis: ABS_Z, IsAxis: true, Glyph: "\u2196"},  // left trigger (axis on Xbox/DS, button on Switch)
		"rt":     {EvdevBtn: BTN_TR2, EvdevAxis: ABS_RZ, IsAxis: true, Glyph: "\u2197"}, // right trigger (axis on Xbox/DS, button on Switch)
	}
}

// buttonAliases are other names the config takes for a button: its place on
// the pad, or the PlayStation print. They read as the Xbox name, which is the
// one the app writes. No Nintendo letters: its A is the east button.
var buttonAliases = map[string]string{
	"south": "a", "east": "b", "west": "x", "north": "y",
	"cross": "a", "circle": "b", "square": "x", "triangle": "y",
	"l1": "lb", "r1": "rb", "l2": "lt", "r2": "rt",
	"share": "select", "create": "select", "options": "start",
}

func canonButton(name string) string {
	if c, ok := buttonAliases[name]; ok {
		return c
	}
	return name
}

// canonCombo writes a toggle_combo with the canonical button names. A combo
// that does not parse is kept as written, so its warning names what the user wrote.
func canonCombo(combo string) string {
	parts := strings.Split(combo, "+")
	for i, p := range parts {
		parts[i] = canonButton(strings.ToLower(strings.TrimSpace(p)))
	}
	if _, err := parseComboString(combo); err != nil {
		return combo
	}
	return strings.Join(parts, "+")
}

// padTable is buttonTable with both driver fixes. Codes trade, glyphs stay with the places.
func padTable(cfg GamepadConfig) map[string]ButtonInfo {
	table := buttonTable(isSwapXY(cfg))
	if isSwapAB(cfg) {
		a, b := table["a"], table["b"]
		a.EvdevBtn, b.EvdevBtn = b.EvdevBtn, a.EvdevBtn
		table["a"], table["b"] = a, b
	}
	return table
}

// ActionMap maps evdev codes to actions, built from config at startup.
type ActionMap struct {
	BtnPress    map[uint16]ActionType // EV_KEY press actions
	BtnRelease  map[uint16]ActionType // EV_KEY release actions (for hold buttons like mouse)
	AxisActions map[uint16]ActionType // ABS axis actions (triggers)
	AxisRelease map[uint16]ActionType // ABS axis release actions (for repeat stop)
}

// BuildActionMap maps the pad to actions. With clicks off ([mouse] enabled = false) the click buttons are free for others.
func BuildActionMap(cfg GamepadConfig, clicks bool) ActionMap {
	return buildActionMap(cfg, clicks, false)
}

// BuildMouseModeMap maps the pad in mouse mode: the clicks, close, Shift (for
// the pointer speed), Enter and the position toggle stay; the keys' buttons
// and the press button lose theirs; one more left and right click, back
// (forward with Shift) and middle click take fixed places (A, west, north, the
// wheel stick's click) unless a kept action is there.
func BuildMouseModeMap(cfg GamepadConfig) ActionMap {
	return buildActionMap(cfg, true, true)
}

var (
	loggedMu sync.Mutex
	logged   = map[string]bool{}
)

// logOnce logs a line the first time only: the maps are built again at every reconnect
func logOnce(line string) {
	loggedMu.Lock()
	defer loggedMu.Unlock()
	if !logged[line] {
		logged[line] = true
		log.Print(line)
	}
}

func buildActionMap(cfg GamepadConfig, clicks, mouseMode bool) ActionMap {
	table := padTable(cfg)
	press := make(map[uint16]ActionType)
	release := make(map[uint16]ActionType)
	axes := make(map[uint16]ActionType)
	axesRelease := make(map[uint16]ActionType)

	setBtn := func(buttonName string, action ActionType) {
		info, ok := table[buttonName]
		if !ok && buttonName != "" { // empty: no button for the action
			log.Printf("Warning: unknown button %q in config", buttonName)
		}
		if !ok {
			return
		}
		if info.IsAxis {
			axes[info.EvdevAxis] = action
			// Dual-map: also register as button for controllers that send digital triggers (Switch Pro)
			if info.EvdevBtn != 0 {
				press[info.EvdevBtn] = action
			}
		} else {
			press[info.EvdevBtn] = action
		}
	}

	b := cfg.Buttons
	// The reader turns the press button into press start and press. The app times the hold.
	// A trigger axis does the same on its edges.
	switch info, ok := table[b.Press]; {
	case mouseMode:
	case ok && info.IsAxis:
		axes[info.EvdevAxis] = ActionPressStart
		axesRelease[info.EvdevAxis] = ActionPress
	default:
		setBtn(b.Press, ActionPress)
	}
	if clicks {
		// mouse mode is on: a tap closes on release, a hold switches mode
		setBtn(b.Close, ActionCloseDown)
		if info, ok := table[b.Close]; ok {
			if info.IsAxis {
				axesRelease[info.EvdevAxis] = ActionCloseUp
			}
			if info.EvdevBtn != 0 {
				release[info.EvdevBtn] = ActionCloseUp
			}
		}
	} else {
		setBtn(b.Close, ActionClose)
	}
	if !mouseMode {
		setBtn(b.Backspace, ActionBackspace)
		setBtn(b.Space, ActionSpace)
	}
	setBtn(b.Shift, ActionShiftOn)
	setBtn(b.Enter, ActionEnter)
	setBtn(b.PositionToggle, ActionPositionToggle)

	// Auto-assign stick clicks: mouse stick click = left click, nav stick click = caps
	mouseClick, capsClick := uint16(BTN_THUMBR), uint16(BTN_THUMBL)
	if cfg.MouseStick == "left" {
		mouseClick, capsClick = BTN_THUMBL, BTN_THUMBR
	}
	if !mouseMode {
		press[capsClick] = ActionCapsToggle
	}
	if clicks {
		press[mouseClick] = ActionLeftClick
		release[mouseClick] = ActionLeftClickRelease
	}

	// Repeatable keys: need release to stop key repeat (buttons and axes)
	for _, pair := range []struct {
		name   string
		action ActionType
	}{
		{b.Backspace, ActionBackspaceRelease},
		{b.Space, ActionSpaceRelease},
		{b.Enter, ActionEnterRelease},
	} {
		if info, ok := table[pair.name]; ok && (!mouseMode || pair.action == ActionEnterRelease) {
			if info.IsAxis {
				axesRelease[info.EvdevAxis] = pair.action
				// Dual-map: also register button release for digital triggers (Switch Pro)
				if info.EvdevBtn != 0 {
					release[info.EvdevBtn] = pair.action
				}
			} else {
				release[info.EvdevBtn] = pair.action
			}
		}
	}

	// Shift is hold-based: digital trigger/button release must end it
	// (analog triggers are handled via the shift axis threshold instead).
	if info, ok := table[b.Shift]; ok && info.EvdevBtn != 0 {
		release[info.EvdevBtn] = ActionShiftOff
	}

	// Mouse clicks need both press and release for hold/drag. A trigger
	// gets the axis and, for digital triggers, the button.
	for _, c := range []struct {
		name     string
		down, up ActionType
	}{
		{b.LeftClick, ActionLeftClick, ActionLeftClickRelease},
		{b.RightClick, ActionRightClick, ActionRightClickRelease},
	} {
		info, ok := table[c.name]
		if !ok || !clicks {
			continue
		}
		if info.IsAxis {
			axes[info.EvdevAxis] = c.down
			axesRelease[info.EvdevAxis] = c.up
		}
		if info.EvdevBtn != 0 {
			press[info.EvdevBtn] = c.down
			release[info.EvdevBtn] = c.up
		}
	}

	if mouseMode {
		caps := "l3"
		if cfg.MouseStick == "left" {
			caps = "r3"
		}
		for _, m := range []struct {
			place, what string
			down, up    ActionType
		}{
			{"a", "Left Click", ActionLeftClick, ActionLeftClickRelease},
			{"x", "Right Click", ActionRightClick, ActionRightClickRelease},
			{"y", "Back", ActionBack, ActionBackRelease},
			{caps, "Middle Click", ActionMiddleClick, ActionMiddleClickRelease},
		} {
			info, ok := table[m.place]
			if !ok || info.EvdevBtn == 0 {
				continue
			}
			code := info.EvdevBtn
			if now, taken := press[code]; taken {
				if now == m.down {
					continue // the config has the click there
				}
				logOnce(fmt.Sprintf("Mouse mode: no %s, its button (%s) has another action", m.what, m.place))
				continue
			}
			press[code], release[code] = m.down, m.up
		}
	}

	return ActionMap{BtnPress: press, BtnRelease: release, AxisActions: axes, AxisRelease: axesRelease}
}

// BuildKeyGlyphs maps keys to Promptfont glyphs, with the button name as text when Promptfont is missing.
func BuildKeyGlyphs(cfg GamepadConfig) map[int]HintItem {
	table := padTable(cfg)
	glyphs := make(map[int]HintItem)
	for _, k := range keyButtons(cfg) {
		if info, ok := table[k.button]; ok {
			glyphs[k.code] = HintItem{Glyph: info.Glyph, Text: strings.ToUpper(k.button)}
		}
	}

	// The Theme key always gets the gear icon. Without Promptfont it shows only
	// if the label font has it (asciiFallback).
	glyphs[0] = HintItem{Glyph: "\u2699", Text: "\u2699"}

	return glyphs
}

type keyButton struct {
	code   int
	button string
}

// keyButtons lists the keys with a button of their own. Caps is on the click of the stick that does not move the mouse.
func keyButtons(cfg GamepadConfig) []keyButton {
	b := cfg.Buttons
	caps := "l3"
	if cfg.MouseStick == "left" {
		caps = "r3"
	}
	return []keyButton{
		{KEY_BACKSPACE, b.Backspace},
		{KEY_SPACE, b.Space},
		{KEY_ENTER, b.Enter},
		{KEY_LEFTSHIFT, b.Shift},
		{KEY_RIGHTSHIFT, b.Shift},
		{KEY_CAPSLOCK, caps},
	}
}

// capsStick says whether the pad has the stick whose click is Caps Lock.
func capsStick(cfg GamepadConfig, sticks padSticks) bool {
	if cfg.MouseStick == "left" {
		return sticks.right
	}
	return sticks.left
}

// padMarks sets what kb shows for the open pad.
// Fields are replaced whole, so a published frame keeps the old ones.
func padMarks(kb *KeyboardState, cfg Config, p ControllerProfile, sticks padSticks, daemon bool) {
	hints := cfg.Theme.KeyHints
	badges, glyphs := BuildKeyBadges(cfg.Gamepad, hints, p), BuildKeyHints(cfg.Gamepad, hints)
	if !capsStick(cfg.Gamepad, sticks) {
		delete(badges, KEY_CAPSLOCK)
		delete(glyphs, KEY_CAPSLOCK)
	}
	kb.Badges, kb.Glyphs = badges, glyphs
	kb.PopupHint = BuildPopupHint(cfg.Gamepad, hints, p)
	kb.SuperHint = BuildSuperHint(cfg.Gamepad, hints, p)
	kb.CloseHint = buttonChip(cfg.Gamepad, cfg.Gamepad.Buttons.Close, hints, p)
	kb.IdleHint = nil
	if cfg.Mouse.Enabled && hints != "off" && !cfg.Theme.Legend { // the legend says it
		kb.IdleHint = modeHint(kb.CloseHint, daemon)
	}
	kb.MouseOff = !cfg.Mouse.Enabled
	if cfg.Theme.Legend {
		kb.Legend = BuildLegend(cfg, hints, p, daemon, sticks)
	}
	if cfg.Mouse.Enabled {
		kb.MouseLegend = BuildMouseLegend(cfg, hints, p, sticks)
	}
}

// modeHint says what the close button does, tapped and held
func modeHint(closeChip []HintItem, daemon bool) []HintItem {
	if len(closeChip) == 0 {
		return nil
	}
	tap, hold := closeChip[0], closeChip[0]
	tap.Label = closeText(daemon)
	hold.Clock, hold.Label = true, "Mouse Mode"
	return []HintItem{tap, hold}
}

// closeText is what a tap of the close button does to the keyboard
func closeText(daemon bool) string {
	if daemon {
		return "Hide"
	}
	return "Close"
}

// BuildKeyHints returns what the keys show with key_hints = generic. Other values leave only the Theme gear.
func BuildKeyHints(cfg GamepadConfig, hints string) map[int]HintItem {
	glyphs := BuildKeyGlyphs(cfg)
	if hints != "generic" {
		return map[int]HintItem{0: glyphs[0]}
	}
	return glyphs
}

// HintItem is one control in a status bar hint, such as "↧ cancel".
type HintItem struct {
	Badge KeyBadge // a pad button, drawn as on the keys; else Glyph or Text
	Glyph string   // Promptfont characters
	Text  string   // shown instead of Glyph without Promptfont
	Label string   // what the control does
	Short string   // Label when the line is too narrow; "" keeps Label
	Shift bool     // "Shift+" before the button: Shift is not on yet
	Clock bool     // a clock after the button: hold it
	Fill  int      // steps of the clock filled while held
}

// Promptfont's d-pad with left and right lit, and with up and down lit
const (
	dpadLeftRight = "\u21a2"
	dpadUpDown    = "\u21a3"
)

// BuildPopupHint lists the accent popup controls with their buttons.
func BuildPopupHint(cfg GamepadConfig, hints string, p ControllerProfile) []HintItem {
	table := padTable(cfg)
	hints, p = chipStyle(hints, p)
	b := cfg.Buttons
	items := []HintItem{{Glyph: dpadLeftRight, Text: "\u25c0\u25b6", Label: "Choose"}}
	for _, m := range []struct{ button, label string }{
		{b.Press, "Release to Type"},
		{b.Close, "Cancel"},
	} {
		if _, ok := table[m.button]; ok {
			items = append(items, HintItem{Badge: buttonBadge(m.button, hints, p, table), Label: m.label})
		}
	}
	return items
}

// BuildSuperHint is the press button's chip, which every key hint starts with.
func BuildSuperHint(cfg GamepadConfig, hints string, p ControllerProfile) []HintItem {
	return buttonChip(cfg, cfg.Buttons.Press, hints, p)
}

// buttonChip is a button's chip for a status bar hint, nil for no button
func buttonChip(cfg GamepadConfig, button, hints string, p ControllerProfile) []HintItem {
	table := padTable(cfg)
	if _, ok := table[button]; !ok {
		return nil
	}
	hints, p = chipStyle(hints, p)
	return []HintItem{{Badge: buttonBadge(button, hints, p, table)}}
}

// comboButtonTable returns the full set of buttons available for toggle combos.
// This is separate from buttonTable because combos need d-pad and guide which
// aren't assignable to OSK actions, and need dual-input info (axis + button codes).
func comboButtonTable(swapXY, swapAB bool) map[string]ComboButton {
	xBtn, yBtn := uint16(BTN_WEST), uint16(BTN_NORTH)
	if swapXY {
		xBtn, yBtn = yBtn, xBtn
	}
	aBtn, bBtn := uint16(BTN_SOUTH), uint16(BTN_EAST)
	if swapAB {
		aBtn, bBtn = bBtn, aBtn
	}
	return map[string]ComboButton{
		"a":          {Name: "a", BtnCodes: []uint16{aBtn}},
		"b":          {Name: "b", BtnCodes: []uint16{bBtn}},
		"x":          {Name: "x", BtnCodes: []uint16{xBtn}},
		"y":          {Name: "y", BtnCodes: []uint16{yBtn}},
		"lb":         {Name: "lb", BtnCodes: []uint16{BTN_TL}},
		"rb":         {Name: "rb", BtnCodes: []uint16{BTN_TR}},
		"l3":         {Name: "l3", BtnCodes: []uint16{BTN_THUMBL}},
		"r3":         {Name: "r3", BtnCodes: []uint16{BTN_THUMBR}},
		"start":      {Name: "start", BtnCodes: []uint16{0x13b}},  // BTN_START
		"select":     {Name: "select", BtnCodes: []uint16{0x13a}}, // BTN_SELECT
		"guide":      {Name: "guide", BtnCodes: []uint16{0x13c}},  // BTN_MODE
		"lt":         {Name: "lt", BtnCodes: []uint16{BTN_TL2}, AxisCode: ABS_Z, AxisVal: 1},
		"rt":         {Name: "rt", BtnCodes: []uint16{BTN_TR2}, AxisCode: ABS_RZ, AxisVal: 1},
		"dpad_up":    {Name: "dpad_up", BtnCodes: []uint16{0x220}, AxisCode: ABS_HAT0Y, AxisVal: -1},   // BTN_DPAD_UP
		"dpad_down":  {Name: "dpad_down", BtnCodes: []uint16{0x221}, AxisCode: ABS_HAT0Y, AxisVal: 1},  // BTN_DPAD_DOWN
		"dpad_left":  {Name: "dpad_left", BtnCodes: []uint16{0x222}, AxisCode: ABS_HAT0X, AxisVal: -1}, // BTN_DPAD_LEFT
		"dpad_right": {Name: "dpad_right", BtnCodes: []uint16{0x223}, AxisCode: ABS_HAT0X, AxisVal: 1}, // BTN_DPAD_RIGHT
		// Shorthand aliases
		"up":    {Name: "dpad_up", BtnCodes: []uint16{0x220}, AxisCode: ABS_HAT0Y, AxisVal: -1},
		"down":  {Name: "dpad_down", BtnCodes: []uint16{0x221}, AxisCode: ABS_HAT0Y, AxisVal: 1},
		"left":  {Name: "dpad_left", BtnCodes: []uint16{0x222}, AxisCode: ABS_HAT0X, AxisVal: -1},
		"right": {Name: "dpad_right", BtnCodes: []uint16{0x223}, AxisCode: ABS_HAT0X, AxisVal: 1},
	}
}

// parseComboString parses a toggle_combo config value like "select+start" into ComboButtons.
// Returns nil, nil if the string is empty (combo disabled).
// Returns error if the string is invalid (unknown button, <2 or >4 buttons, duplicates).
func parseComboString(combo string) ([]ComboButton, error) {
	return parseComboSwap(combo, false, false)
}

func parseComboSwap(combo string, swapXY, swapAB bool) ([]ComboButton, error) {
	combo = strings.TrimSpace(combo)
	if combo == "" {
		return nil, nil
	}

	table := comboButtonTable(swapXY, swapAB)
	parts := strings.Split(combo, "+")

	if len(parts) < 2 {
		return nil, fmt.Errorf("toggle_combo requires at least 2 buttons, got %d", len(parts))
	}
	if len(parts) > 4 {
		return nil, fmt.Errorf("toggle_combo supports at most 4 buttons, got %d", len(parts))
	}

	seen := make(map[string]bool)
	var buttons []ComboButton
	for _, name := range parts {
		name = strings.TrimSpace(strings.ToLower(name))
		cb, ok := table[canonButton(name)]
		if !ok {
			return nil, fmt.Errorf("unknown button in toggle_combo: %q", name)
		}
		// Deduplicate using canonical name (catches "up" + "dpad_up")
		if seen[cb.Name] {
			return nil, fmt.Errorf("duplicate button in toggle_combo: %q", name)
		}
		seen[cb.Name] = true
		buttons = append(buttons, cb)
	}

	return buttons, nil
}
