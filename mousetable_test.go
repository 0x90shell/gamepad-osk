package main

import (
	"encoding/binary"
	"io"
	"os"
	"slices"
	"testing"
	"time"
)

// The mouse-mode table: clicks, close, Shift, Enter and Start stay; left
// click, right click, back and middle on A, west, north and the wheel stick's
// click; the keys' buttons and the press button lose theirs
func TestMouseModeMap(t *testing.T) {
	cfg := DefaultConfig()
	m := BuildMouseModeMap(cfg.Gamepad)
	table := padTable(cfg.Gamepad)
	west, north := table["x"].EvdevBtn, table["y"].EvdevBtn
	for code, want := range map[uint16]ActionType{
		BTN_SOUTH: ActionLeftClick, BTN_EAST: ActionCloseDown, west: ActionRightClick, north: ActionBack,
		BTN_THUMBL: ActionMiddleClick, BTN_THUMBR: ActionLeftClick, BTN_TR: ActionLeftClick, BTN_TL: ActionRightClick,
		0x13b: ActionPositionToggle,
	} {
		if got := m.BtnPress[code]; got != want {
			t.Errorf("press 0x%x = %v, want %v", code, got, want)
		}
	}
	for code, want := range map[uint16]ActionType{BTN_SOUTH: ActionLeftClickRelease, west: ActionRightClickRelease, north: ActionBackRelease, BTN_THUMBL: ActionMiddleClickRelease} {
		if got := m.BtnRelease[code]; got != want {
			t.Errorf("release 0x%x = %v, want %v", code, got, want)
		}
	}
	if m.AxisActions[ABS_Z] != ActionShiftOn || m.AxisActions[ABS_RZ] != ActionEnter || m.AxisRelease[ABS_RZ] != ActionEnterRelease {
		t.Errorf("triggers: %v %v, want Shift and Enter kept", m.AxisActions, m.AxisRelease)
	}
	for _, actions := range []map[uint16]ActionType{m.BtnPress, m.BtnRelease, m.AxisActions, m.AxisRelease} {
		for code, a := range actions {
			if slices.Contains([]ActionType{ActionPress, ActionPressStart, ActionBackspace, ActionSpace, ActionCapsToggle,
				ActionBackspaceRelease, ActionSpaceRelease}, a) {
				t.Errorf("0x%x does %v in mouse mode", code, a)
			}
		}
	}
	// the keyboard's table is unchanged
	if k := BuildActionMap(cfg.Gamepad, true); k.BtnPress[west] != ActionBackspace || k.BtnPress[BTN_THUMBL] != ActionCapsToggle {
		t.Errorf("keyboard table changed: west %v, l3 %v", k.BtnPress[west], k.BtnPress[BTN_THUMBL])
	}
}

// Right click and back are places: they follow swap_xy; middle follows the wheel stick
func TestMouseModeMapPlaces(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.SwapXY, cfg.Gamepad.MouseStick = "true", "left"
	m := BuildMouseModeMap(cfg.Gamepad)
	if m.BtnPress[BTN_NORTH] != ActionRightClick || m.BtnPress[BTN_WEST] != ActionBack {
		t.Errorf("swap_xy: north %v, west %v; want right click on the west place (BTN_NORTH), back on north", m.BtnPress[BTN_NORTH], m.BtnPress[BTN_WEST])
	}
	if m.BtnPress[BTN_THUMBR] != ActionMiddleClick || m.BtnPress[BTN_THUMBL] != ActionLeftClick {
		t.Errorf("mouse stick left: r3 %v, l3 %v; want middle on r3", m.BtnPress[BTN_THUMBR], m.BtnPress[BTN_THUMBL])
	}
}

// A place that carries a kept action keeps it: the mode's action is left out
func TestMouseModeMapTakenPlace(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.Buttons.LeftClick, cfg.Gamepad.Buttons.Enter = "x", "y"
	m := BuildMouseModeMap(cfg.Gamepad)
	table := padTable(cfg.Gamepad)
	if m.BtnPress[table["x"].EvdevBtn] != ActionLeftClick || m.BtnPress[table["y"].EvdevBtn] != ActionEnter {
		t.Errorf("x %v, y %v; want left click and Enter kept", m.BtnPress[table["x"].EvdevBtn], m.BtnPress[table["y"].EvdevBtn])
	}
	for _, a := range m.BtnPress {
		if a == ActionBack {
			t.Errorf("back mapped though its place is taken: %v", m.BtnPress)
		}
	}
}

// A in mouse mode: a left click, whatever types keys; a click or kept action the config puts there stays
func TestMouseModeMapA(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(b *ButtonsConfig)
		want ActionType
	}{
		{"left click on a", func(b *ButtonsConfig) { b.LeftClick, b.Press = "a", "rb" }, ActionLeftClick},
		{"right click on a", func(b *ButtonsConfig) { b.RightClick, b.Press = "a", "lb" }, ActionRightClick},
		{"enter on a", func(b *ButtonsConfig) { b.Enter, b.Press = "a", "rt" }, ActionEnter},
		{"close on a", func(b *ButtonsConfig) { b.Close, b.Press = "a", "b" }, ActionCloseDown},
		{"shift on a", func(b *ButtonsConfig) { b.Shift, b.Press = "a", "lt" }, ActionShiftOn},
		{"flip on a", func(b *ButtonsConfig) { b.PositionToggle, b.Press = "a", "start" }, ActionPositionToggle},
		{"backspace on a", func(b *ButtonsConfig) { b.Backspace, b.Press = "a", "x" }, ActionLeftClick},
	} {
		cfg := DefaultConfig()
		c.set(&cfg.Gamepad.Buttons)
		if got := BuildMouseModeMap(cfg.Gamepad).BtnPress[BTN_SOUTH]; got != c.want {
			t.Errorf("%s: A does %v, want %v", c.name, got, c.want)
		}
	}
	cfg := DefaultConfig()
	cfg.Gamepad.SwapAB = "true"
	if m := BuildMouseModeMap(cfg.Gamepad); m.BtnPress[BTN_EAST] != ActionLeftClick || m.BtnPress[BTN_SOUTH] != ActionCloseDown {
		t.Errorf("swap_ab: east %v, south %v; want the click on the button that types", m.BtnPress[BTN_EAST], m.BtnPress[BTN_SOUTH])
	}
}

// Two left-click buttons held: the last one let go ends the drag
func TestReaderTwoLeftClicks(t *testing.T) {
	gp := newModeGamepad()
	for _, first := range []uint16{BTN_SOUTH, BTN_TR, BTN_THUMBR} {
		for _, second := range []uint16{BTN_SOUTH, BTN_TR, BTN_THUMBR} {
			if first == second {
				continue
			}
			gp.feed(evdevEV_KEY, BTN_SOUTH, 0)
			gp.feed(evdevEV_KEY, first, 1)
			gp.feed(evdevEV_KEY, second, 1)
			if got := gp.feed(evdevEV_KEY, first, 0); len(got) != 0 {
				t.Errorf("0x%x let go with 0x%x held = %v, want nothing", first, second, got)
			}
			if got := actionTypes(gp.feed(evdevEV_KEY, second, 0)); !slices.Equal(got, []ActionType{ActionLeftClickRelease}) {
				t.Errorf("0x%x let go last = %v, want the release", second, got)
			}
		}
	}
	west := padTable(gp.config.Gamepad)["x"].EvdevBtn
	gp.feed(evdevEV_KEY, west, 1)
	gp.feed(evdevEV_KEY, BTN_TL, 1)
	if got := gp.feed(evdevEV_KEY, west, 0); len(got) != 0 {
		t.Errorf("X let go with LB held = %v, want nothing", got)
	}
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_TL, 0)); !slices.Equal(got, []ActionType{ActionRightClickRelease}) {
		t.Errorf("LB let go last = %v, want the release", got)
	}
	// a right click held does not keep the left one
	gp.feed(evdevEV_KEY, BTN_TL, 1)
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, []ActionType{ActionLeftClickRelease}) {
		t.Errorf("A let go with LB held = %v, want the release", got)
	}
}

// RB held into mouse mode sent its click before the switch, which let go of it: it does not keep A's click down.
// Nor does a button whose release the toggle combo swallowed.
func TestReaderClickAfterSwitchLetsGo(t *testing.T) {
	want := []ActionType{ActionLeftClickRelease}
	gp := newTestGamepad()
	gp.feed(evdevEV_KEY, BTN_TR, 1)
	gp.SetMouseMode(true)
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, want) {
		t.Errorf("A let go with RB held since the keyboard = %v, want the release", got)
	}
	gp = newModeGamepad()
	gp.feed(evdevEV_KEY, BTN_TR, 1)
	gp.comboSwallow[BTN_TR] = true
	gp.feed(evdevEV_KEY, BTN_TR, 0)
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, want) {
		t.Errorf("A let go after a swallowed RB = %v, want the release", got)
	}
}

// Left click on a trigger counts too, in both orders
func TestReaderTriggerLeftClick(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.Buttons.LeftClick, cfg.Gamepad.Buttons.Enter = "rt", "rb"
	gp := newTestGamepad()
	gp.config = cfg
	gp.keyMap, gp.modeMap = BuildActionMap(cfg.Gamepad, true), BuildMouseModeMap(cfg.Gamepad)
	gp.SetMouseMode(true)
	gp.feed(evdevEV_ABS, ABS_RZ, 255)
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	if got := gp.feed(evdevEV_KEY, BTN_SOUTH, 0); len(got) != 0 {
		t.Errorf("A let go with RT held = %v, want nothing", got)
	}
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	if got := gp.feed(evdevEV_ABS, ABS_RZ, 0); len(got) != 0 {
		t.Errorf("RT let go with A held = %v, want nothing", got)
	}
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, []ActionType{ActionLeftClickRelease}) {
		t.Errorf("A let go last = %v, want the release", got)
	}
}

// A held for a click while mouse mode ends types nothing when let go; the next press types
func TestReaderClickHeldOutOfMouseMode(t *testing.T) {
	gp := newModeGamepad()
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	gp.SetMouseMode(false)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, []ActionType{ActionLeftClickRelease}) {
		t.Errorf("A let go on the keyboard = %v, want only the click's release", got)
	}
	got := actionTypes(append(gp.feed(evdevEV_KEY, BTN_SOUTH, 1), gp.feed(evdevEV_KEY, BTN_SOUTH, 0)...))
	if !slices.Equal(got, []ActionType{ActionPressStart, ActionPress}) {
		t.Errorf("the next press = %v, want it to type", got)
	}
	// RB clicks on the keyboard too: pressed after the switch, its drag outlives A
	gp.SetMouseMode(true)
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	gp.SetMouseMode(false)
	gp.feed(evdevEV_KEY, BTN_TR, 1)
	if got := gp.feed(evdevEV_KEY, BTN_SOUTH, 0); len(got) != 0 {
		t.Errorf("A let go with RB dragging = %v, want nothing", got)
	}
	gp.feed(evdevEV_KEY, BTN_TR, 0)
	// B's hold switches the mode while B is down: its release still reaches the app
	gp.SetMouseMode(true)
	gp.feed(evdevEV_KEY, BTN_EAST, 1)
	gp.SetMouseMode(false)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_EAST, 0)); !slices.Equal(got, []ActionType{ActionCloseUp}) {
		t.Errorf("B let go after the switch = %v, want the close button's release", got)
	}
	// X the same way: no Backspace release, only the click's
	west := padTable(gp.config.Gamepad)["x"].EvdevBtn
	gp.SetMouseMode(true)
	gp.feed(evdevEV_KEY, west, 1)
	gp.SetMouseMode(false)
	if got := actionTypes(gp.feed(evdevEV_KEY, west, 0)); !slices.Equal(got, []ActionType{ActionRightClickRelease}) {
		t.Errorf("X let go on the keyboard = %v, want only the click's release", got)
	}
	// down on the keyboard, let go in mouse mode: nothing stays behind
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	gp.SetMouseMode(true)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, []ActionType{ActionLeftClickRelease}) {
		t.Errorf("A let go in mouse mode = %v, want a click's release", got)
	}
	gp.SetMouseMode(false)
	got = actionTypes(append(gp.feed(evdevEV_KEY, BTN_SOUTH, 1), gp.feed(evdevEV_KEY, BTN_SOUTH, 0)...))
	if !slices.Equal(got, []ActionType{ActionPressStart, ActionPress}) {
		t.Errorf("after a round trip = %v, want it to type", got)
	}
}

// newModeGamepad is a reader in mouse mode with no notch yet (the switch
// stamps one on gp.clock, the real one here; tests set their own after).
// A test that switches modes itself must set its fake clock first, or the
// real-clock stamp makes every gap check pass for the wrong reason.
func newModeGamepad() *GamepadReader {
	gp := newTestGamepad()
	gp.SetMouseMode(true)
	gp.wheelNotch = time.Time{}
	return gp
}

// The reader in mouse mode: the table, the press button, the d-pad and the nav stick
func TestReaderMouseMode(t *testing.T) {
	gp := newModeGamepad()
	west := padTable(gp.config.Gamepad)["x"].EvdevBtn
	if got := actionTypes(gp.feed(evdevEV_KEY, west, 1)); !slices.Equal(got, []ActionType{ActionRightClick}) {
		t.Errorf("X = %v, want a right click", got)
	}
	gp.feed(evdevEV_KEY, west, 0)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 1)); !slices.Equal(got, []ActionType{ActionLeftClick}) {
		t.Errorf("A in mouse mode = %v, want a left click", got)
	}
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_SOUTH, 0)); !slices.Equal(got, []ActionType{ActionLeftClickRelease}) {
		t.Errorf("A let go in mouse mode = %v, want the click's release", got)
	}
	if got := gp.feed(evdevEV_ABS, ABS_HAT0Y, 1); len(got) != 1 || got[0].Type != ActionArrow || got[0].DY != 1 {
		t.Errorf("d-pad down = %+v, want an arrow down", got)
	}
	gp.feed(evdevEV_ABS, ABS_HAT0Y, 0)
	if got := gp.feed(evdevEV_KEY, BTN_DPAD_LEFT, 1); len(got) != 1 || got[0].Type != ActionArrow || got[0].DX != -1 {
		t.Errorf("DS3 d-pad left = %+v, want an arrow left", got)
	}
	gp.feed(evdevEV_KEY, BTN_DPAD_LEFT, 0)
	if got := gp.feed(evdevEV_ABS, ABS_Y, -32768); len(got) != 0 || gp.navY.Direction != 0 {
		t.Errorf("nav stick up in mouse mode = %v (direction %d), want no cursor move", got, gp.navY.Direction)
	}
	if !gp.wheelPushed() {
		t.Error("nav stick up: the wheel does not count as pushed")
	}

	gp.SetMouseMode(false)
	if got := gp.feed(evdevEV_ABS, ABS_HAT0Y, 1); len(got) != 1 || got[0].Type != ActionNavigate {
		t.Errorf("d-pad down on the keyboard = %+v, want a cursor move", got)
	}
	if got := actionTypes(gp.feed(evdevEV_KEY, west, 1)); !slices.Equal(got, []ActionType{ActionBackspace}) {
		t.Errorf("X on the keyboard = %v, want backspace", got)
	}
}

// A switch starts the d-pad and stick from rest; a reconnect keeps the mode
func TestReaderSetMouseMode(t *testing.T) {
	gp := newTestGamepad()
	gp.feed(evdevEV_ABS, ABS_HAT0X, 1)
	gp.SetMouseMode(true)
	if gp.dpadX.Direction != 0 {
		t.Error("a d-pad held through the switch kept repeating")
	}
	gp.initButtonMap() // as at a reconnect
	west := padTable(gp.config.Gamepad)["x"].EvdevBtn
	if gp.actionMap.BtnPress[west] != ActionRightClick {
		t.Errorf("after a reconnect in mouse mode: X %v, want right click", gp.actionMap.BtnPress[west])
	}
	gp.hasAxis[ABS_Z], gp.hasAxis[ABS_RZ] = true, true
	gp.initButtonMap()
	if _, ok := gp.modeMap.BtnPress[BTN_TL2]; ok {
		t.Error("mouse-mode table keeps the trigger button on a pad that sends the axis too (fires twice)")
	}
}

// The wheel: one notch at once, then wheelRate notches a second at full
// tilt, the same whether read every frame or every fourth; push up scrolls up
func TestWheelSteps(t *testing.T) {
	total := func(every time.Duration) (first, sum int) {
		gp := newModeGamepad()
		now := time.Unix(1000, 0)
		gp.clock = func() time.Time { return now }
		gp.navRawX, gp.navRawY = 0.1, -1 // up, a little right: straight up
		_, first = gp.wheelSteps()
		for range time.Second / every {
			now = now.Add(every)
			dx, dy := gp.wheelSteps()
			if dx != 0 {
				t.Errorf("a straight push turned the wheel sideways (%d)", dx)
			}
			sum += dy
		}
		return first, sum
	}
	f1, s1 := total(mouseStep)
	f4, s4 := total(4 * mouseStep)
	if f1 != 1 || f4 != 1 {
		t.Errorf("first notch %d, %d; want 1 up at once", f1, f4)
	}
	if s1 < wheelRate-1 || s1 > wheelRate+1 || s4 < s1-1 || s4 > s1+1 {
		t.Errorf("notches in 1 s: %d every frame, %d every 4th; want about %v both", s1, s4, wheelRate)
	}

	gp := newModeGamepad()
	now := time.Unix(1000, 0)
	gp.clock = func() time.Time { return now }
	gp.navRawX = 1
	gp.wheelSteps()
	now = now.Add(time.Second) // a stall: capped as the pointer is
	if dx, _ := gp.wheelSteps(); dx > int(wheelRate*maxMouseSteps*mouseStep.Seconds())+1 {
		t.Errorf("a 1 s stall turned %d notches at once", dx)
	}
	gp.navRawX = 0.01 // back inside the deadzone
	if dx, dy := gp.wheelSteps(); dx != 0 || dy != 0 || !gp.wheelLast.IsZero() {
		t.Errorf("at rest: %d, %d, timer kept %v", dx, dy, !gp.wheelLast.IsZero())
	}
	gp.SetMouseMode(false)
	gp.navRawY = -1
	if _, dy := gp.wheelSteps(); dy != 0 {
		t.Error("the wheel turned on the keyboard")
	}
}

// rels reads the REL events the injector wrote, as code to total
func (l *testLoop) rels() map[uint16]int32 {
	l.tst.Helper()
	_ = l.pw.Close()
	data, err := io.ReadAll(l.pr)
	if err != nil {
		l.tst.Fatal(err)
	}
	out := map[uint16]int32{}
	for i := 0; i+24 <= len(data); i += 24 {
		if binary.LittleEndian.Uint16(data[i+16:]) == 2 { // EV_REL
			out[binary.LittleEndian.Uint16(data[i+18:])] += int32(binary.LittleEndian.Uint32(data[i+20:])) //nolint:gosec // G115: event value
		}
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		l.tst.Fatal(err)
	}
	l.pr, l.pw = pr, pw
	l.app.inj.fd = pw
	l.tst.Cleanup(func() { _ = pr.Close(); _ = pw.Close() })
	return out
}

// The app: wheel, arrows, Shift+up/down for the speed, the extra buttons
func TestMouseModeActions(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	do := func(a Action) { app.handleAction(a, kb, app.inj, app.out()) }
	app.rend.dirtyFrames = 0
	do(Action{Type: ActionScroll, DX: -1, DY: 2})
	if r := l.rels(); r[relWheel] != 2 || r[relHWheel] != -1 {
		t.Errorf("scroll: %v, want wheel 2 up, 1 left", r)
	}
	if app.rend.dirtyFrames != 0 {
		t.Error("a scroll redrew the keyboard")
	}
	do(Action{Type: ActionArrow, DY: 1})
	do(Action{Type: ActionArrow, DX: -1})
	if k := l.keys(); !slices.Contains(k, keyEvent{KEY_DOWN, 1}) || !slices.Contains(k, keyEvent{KEY_LEFT, 1}) {
		t.Errorf("arrows sent %v, want Down and Left", k)
	}
	before := app.config.Mouse.Sensitivity
	do(Action{Type: ActionShiftOn})
	do(Action{Type: ActionArrow, DY: -1})
	if app.config.Mouse.Sensitivity != before+2 || l.pad.sensitivity != before+2 {
		t.Errorf("Shift+up: speed %d (pad %d), want %d", app.config.Mouse.Sensitivity, l.pad.sensitivity, before+2)
	}
	do(Action{Type: ActionArrow, DY: 1})
	if app.config.Mouse.Sensitivity != before {
		t.Errorf("Shift+down: speed %d, want %d", app.config.Mouse.Sensitivity, before)
	}
	do(Action{Type: ActionArrow, DX: 1}) // left and right stay arrows
	if k := l.keys(); slices.Contains(k, keyEvent{KEY_UP, 1}) || slices.Contains(k, keyEvent{KEY_DOWN, 1}) || !slices.Contains(k, keyEvent{KEY_RIGHT, 1}) {
		t.Errorf("with Shift sent %v, want Right only", k)
	}
	do(Action{Type: ActionShiftOff})
	for a, want := range map[ActionType]keyEvent{
		ActionBack: {0x113, 1}, ActionMiddleClick: {0x112, 1}, ActionMiddleClickRelease: {0x112, 0},
	} {
		do(Action{Type: a})
		if k := l.keys(); !slices.Equal(k, []keyEvent{want}) {
			t.Errorf("%v sent %v, want %v", a, k, want)
		}
	}
	// back is forward with Shift held; the release lets go of both, whatever Shift does meanwhile
	do(Action{Type: ActionShiftOn})
	_ = l.keys()
	do(Action{Type: ActionBack})
	if k := l.keys(); !slices.Equal(k, []keyEvent{{0x114, 1}}) {
		t.Errorf("back with Shift sent %v, want forward", k)
	}
	do(Action{Type: ActionShiftOff})
	_ = l.keys()
	do(Action{Type: ActionBackRelease})
	if k := l.keys(); !slices.Contains(k, keyEvent{0x113, 0}) || !slices.Contains(k, keyEvent{0x114, 0}) {
		t.Errorf("back let go sent %v, want both up", k)
	}
}

// Every way out of mouse mode reaches the reader at the next read; held
// extra buttons are let go
func TestMouseModeReachesPad(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	l.closeDown()
	l.advance(2000)
	app.checkTimers()
	app.pollPad()
	if !l.pad.mouseMode {
		t.Fatal("the switch did not reach the reader")
	}
	app.handleAction(Action{Type: ActionBack}, app.kb, app.inj, app.out())
	_ = l.keys()
	app.togglePending = true
	app.applyToggle() // hide
	if k := l.keys(); !slices.Contains(k, keyEvent{0x113, 0}) || !slices.Contains(k, keyEvent{0x112, 0}) || !slices.Contains(k, keyEvent{0x114, 0}) {
		t.Errorf("hide let go of %v, want back, forward and middle up", k)
	}
	app.pollPad()
	if l.pad.mouseMode {
		t.Error("the hide did not reach the reader")
	}
}

// The wheel sideways: right is positive; the instant notch takes the axis
// pushed most; a push again within wheelInstantGap gets none; a switch
// starts the wheel from rest
func TestWheelSideways(t *testing.T) {
	gp := newModeGamepad()
	now := time.Unix(1000, 0)
	gp.clock = func() time.Time { return now }
	gp.navRawX, gp.navRawY = 0.3, -0.25 // just out of the deadzone, up and more right
	if dx, dy := gp.wheelSteps(); dx != 1 || dy != 0 {
		t.Errorf("instant notch on a slant = %d, %d; want 1 right only", dx, dy)
	}
	gp.navRawX, gp.navRawY = 1, 0
	sum := 0
	for range 60 {
		now = now.Add(mouseStep)
		dx, _ := gp.wheelSteps()
		sum += dx
	}
	if sum < wheelRate-1 {
		t.Errorf("1 s right: %d notches, want about %v right", sum, wheelRate)
	}
	gp.navRawX = 0 // rest, then a push again at once
	gp.wheelSteps()
	now = now.Add(50 * time.Millisecond)
	gp.navRawX = 0.3
	if dx, _ := gp.wheelSteps(); dx != 0 {
		t.Errorf("push again 50 ms after a notch turned %d at once, want none", dx)
	}
	gp.navRawX = 0
	gp.wheelSteps()
	now = now.Add(wheelInstantGap)
	gp.navRawX = -0.3
	if dx, _ := gp.wheelSteps(); dx != -1 {
		t.Errorf("push left after a rest = %d, want 1 left at once", dx)
	}
	gp.wheelRemX = 0.9
	now = now.Add(time.Second) // the last notch long past: only the switch stops an instant one
	gp.SetMouseMode(false)
	gp.SetMouseMode(true) // stamps the notch on gp.clock: the fake one here
	if gp.wheelRemX != 0 || gp.navRawX != 0 || !gp.wheelLast.IsZero() {
		t.Errorf("after a switch: remainder %v, stick %v, timer kept %v", gp.wheelRemX, gp.navRawX, !gp.wheelLast.IsZero())
	}
	gp.navRawX = 1 // held into mouse mode: no instant notch
	if dx, _ := gp.wheelSteps(); dx != 0 {
		t.Errorf("a stick held into mouse mode turned %d at once, want none", dx)
	}
}

// The instant notch alone starts the gap: a wobble back out within it gets none
func TestWheelInstantGapAfterInstant(t *testing.T) {
	gp := newModeGamepad()
	now := time.Unix(1000, 0)
	gp.clock = func() time.Time { return now }
	gp.wheelNotch = time.Time{}
	gp.navRawY = -0.4
	if _, dy := gp.wheelSteps(); dy != 1 {
		t.Fatalf("first push = %d, want 1 at once", dy)
	}
	gp.navRawY = 0
	gp.wheelSteps()
	now = now.Add(40 * time.Millisecond)
	gp.navRawY = -0.4
	if _, dy := gp.wheelSteps(); dy != 0 {
		t.Errorf("a wobble 40 ms after the instant notch turned %d, want none", dy)
	}
}

// Exactly at the deadzone the wheel is at rest
func TestWheelAtDeadzone(t *testing.T) {
	gp := newModeGamepad()
	gp.navRawX = gp.config.Gamepad.Deadzone
	if gp.wheelPushed() {
		t.Error("a stick exactly at the deadzone counts as pushed")
	}
}

// The loop keeps polling while the wheel stick is pushed (a stick held still
// sends no events), in mouse mode only
func TestNeedsPollingWheel(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	gp := newModeGamepad()
	gp.fd = r
	gp.navRawY = -1
	if !gp.NeedsPolling() {
		t.Error("wheel pushed in mouse mode: no polling")
	}
	gp.mouseMode = false
	if gp.NeedsPolling() {
		t.Error("the same push on the keyboard polls (the nav repeat has its own state)")
	}
	gp.fd = nil
}

// A pad lost in mouse mode lets go of back, forward and middle
func TestPadLossReleasesModeButtons(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.kb.MouseMode = true
	app.kb.ShiftHeld = true // forward
	app.handleAction(Action{Type: ActionBack}, app.kb, app.inj, app.out())
	_ = l.keys()
	l.pad.loseOnRead = true
	app.pollPad()
	if k := l.keys(); !slices.Contains(k, keyEvent{0x112, 0}) || !slices.Contains(k, keyEvent{0x113, 0}) || !slices.Contains(k, keyEvent{0x114, 0}) {
		t.Errorf("pad loss let go of %v, want middle, back and forward up", k)
	}
}

// The settings window's handback switches the reader to the keyboard before its sync
func TestHandbackModeBeforeSync(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.kb.MouseMode = true
	app.pollPad()
	var modeAtSync bool
	l.pad.onSync = func() { modeAtSync = l.pad.mouseMode }
	app.syncPending = true
	app.applyToggle()
	if l.pad.syncs != 1 || modeAtSync {
		t.Errorf("syncs %d, reader in mouse mode at the sync %v; want the keyboard's table", l.pad.syncs, modeAtSync)
	}
}

// A stick held still through a switch is read at the switch: into mouse mode
// it scrolls (timed, no instant notch); back on the keyboard it navigates
// after the repeat delay, not at once
func TestSwitchReadsHeldStick(t *testing.T) {
	gp := newTestGamepad()
	now := time.Unix(1000, 0)
	gp.clock = func() time.Time { return now }
	gp.switchMode(true, map[uint16]int32{ABS_X: 0, ABS_Y: -32768})
	if !gp.wheelPushed() {
		t.Fatal("stick held up into mouse mode: the wheel does not count it")
	}
	if _, dy := gp.wheelSteps(); dy != 0 {
		t.Errorf("held into mouse mode: %d notches at once, want none", dy)
	}
	now = now.Add(4 * mouseStep)
	if _, dy := gp.wheelSteps(); dy < 1 {
		t.Errorf("held into mouse mode: %d notches after 4 frames, want the timed scroll", dy)
	}
	gp.switchMode(false, map[uint16]int32{ABS_X: 32767, ABS_Y: -32768}) // a diagonal: two axes, a second move queued
	if gp.navY.Direction != -1 || gp.navX.Direction != 1 || len(gp.pendingNav) != 0 {
		t.Errorf("held up-right back onto the keyboard: directions %d, %d, pending %v; want right and up, nothing queued",
			gp.navX.Direction, gp.navY.Direction, gp.pendingNav)
	}
}
