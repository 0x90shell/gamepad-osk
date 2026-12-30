package main

// Settings window input: the pad's buttons by place, fixed, not the mapping

type settingsControl int

const (
	ctlNone settingsControl = iota
	ctlConfirm
	ctlBack
	ctlPrevPage
	ctlNextPage
	ctlSave
	ctlRevert
	ctlLeaveTest // the pad test's leave: back to Buttons
)

// padRouter turns raw buttons into window controls. The places are fixed;
// only the confirm side follows the keyboard's Type button. A button's
// release counts only after its press was seen, so one held while the window
// opened does nothing.
type padRouter struct {
	place map[uint16]string // evdev code -> config name of its place
	seen  map[uint16]bool
	fine  bool // west held: sliders step by one grid unit
	// confirm and back: south and east, traded when Type is on b
	confirm, back string
}

func newPadRouter(g GamepadConfig, userPress string) *padRouter {
	r := &padRouter{place: map[uint16]string{}, seen: map[uint16]bool{}, confirm: "a", back: "b"}
	if userPress == "b" {
		r.confirm, r.back = "b", "a"
	}
	for name, info := range padTable(g) {
		switch name {
		case "a", "b", "x", "y", "lb", "rb", "start", "select":
			r.place[info.EvdevBtn] = name
		}
	}
	return r
}

// button takes one raw button event. Confirm, LB and RB act on the press;
// back, Start, Select and north on the release.
func (r *padRouter) button(code uint16, pressed bool) settingsControl {
	name := r.place[code]
	if name == "x" {
		r.fine = pressed
		return ctlNone
	}
	if pressed {
		r.seen[code] = true
		switch name {
		case r.confirm:
			return ctlConfirm
		case "lb":
			return ctlPrevPage
		case "rb":
			return ctlNextPage
		}
		return ctlNone
	}
	if !r.seen[code] {
		return ctlNone
	}
	delete(r.seen, code)
	switch name {
	case r.back:
		return ctlBack
	case "start":
		return ctlSave
	case "select":
		return ctlNextPage
	case "y":
		return ctlRevert
	}
	return ctlNone
}

// newSettingsReader is the window's pad reader: the user's pad, device and
// driver fixes, raw buttons, no mouse, no combo, the left stick navigates
func newSettingsReader(user Config) *GamepadReader {
	cfg := user
	cfg.Mouse.Enabled = false
	cfg.Gamepad.ToggleCombo = ""
	cfg.Gamepad.MouseStick = "right"
	gp := NewGamepadReader(cfg)
	gp.rawButtons = true
	return gp
}
