package main

import (
	"fmt"
	"os"
	"testing"
)

// rawReader is the window's reader as if it had opened a pad from driver
func rawReader(t *testing.T, cfg Config, driver string) *GamepadReader {
	t.Helper()
	gp := newSettingsReader(cfg)
	gp.applyDevice(deviceInfo{Name: "test pad", Driver: driver})
	return gp
}

// pressRaw sends one button event through the reader and the router
func pressRaw(t *testing.T, gp *GamepadReader, r *padRouter, code uint16, down bool) settingsControl {
	t.Helper()
	v := int32(0)
	if down {
		v = 1
	}
	a := gp.handleButton(code, v)
	if a.Type != ActionButton || a.Code != code || a.Pressed != down {
		t.Fatalf("button 0x%x %v: action %+v, want a raw button", code, down, a)
	}
	return r.button(a.Code, a.Pressed)
}

// Every place on every pad setup: the window's control lands on the button
// at that place, whatever the mapping, with confirm and back traded when
// Type is on b
func TestSettingsPadPlaces(t *testing.T) {
	for _, driver := range []string{"xpad", "sony", ""} {
		for _, ab := range []string{"false", "true"} {
			for _, xy := range []string{"auto", "false", "true"} {
				for _, press := range []string{"a", "b", "x"} {
					cfg := DefaultConfig()
					cfg.Gamepad.SwapAB, cfg.Gamepad.SwapXY = ab, xy
					assignButton(&cfg.Gamepad.Buttons, "press", press)
					gp := rawReader(t, cfg, driver)
					r := newPadRouter(gp.config.Gamepad, cfg.Gamepad.Buttons.Press)
					table := padTable(gp.config.Gamepad)
					name := fmt.Sprintf("%s ab=%s xy=%s press=%s", driver, ab, xy, press)
					confirm, back := "a", "b"
					if press == "b" {
						confirm, back = "b", "a"
					}
					code := func(place string) uint16 { return table[place].EvdevBtn }
					// press-acting controls
					for place, want := range map[string]settingsControl{confirm: ctlConfirm, "lb": ctlPrevPage, "rb": ctlNextPage} {
						if got := pressRaw(t, gp, r, code(place), true); got != want {
							t.Errorf("%s: %s down gave %v, want %v", name, place, got, want)
						}
						pressRaw(t, gp, r, code(place), false)
					}
					// release-acting controls: nothing on the press, the control on the release
					for place, want := range map[string]settingsControl{back: ctlBack, "start": ctlSave, "select": ctlNextPage} {
						if got := pressRaw(t, gp, r, code(place), true); got != ctlNone {
							t.Errorf("%s: %s down gave %v, want nothing yet", name, place, got)
						}
						if got := pressRaw(t, gp, r, code(place), false); got != want {
							t.Errorf("%s: %s up gave %v, want %v", name, place, got, want)
						}
					}
					// west held: fine steps
					pressRaw(t, gp, r, code("x"), true)
					if !r.fine {
						t.Errorf("%s: west held, no fine step", name)
					}
					pressRaw(t, gp, r, code("x"), false)
					if r.fine {
						t.Errorf("%s: west let go, fine step stays", name)
					}
					// north does nothing
					if got := pressRaw(t, gp, r, code("y"), true); got != ctlNone {
						t.Errorf("%s: north gave %v", name, got)
					}
				}
			}
		}
	}
}

// The physical west button is fine step on an xpad pad (which sends
// BTN_NORTH for it) and on a DualShock (BTN_WEST)
func TestSettingsWestIsPhysical(t *testing.T) {
	for driver, physWest := range map[string]uint16{"xpad": BTN_NORTH, "sony": BTN_WEST} {
		gp := rawReader(t, DefaultConfig(), driver)
		r := newPadRouter(gp.config.Gamepad, "a")
		pressRaw(t, gp, r, physWest, true)
		if !r.fine {
			t.Errorf("%s: the west button (0x%x) is not fine step", driver, physWest)
		}
	}
}

// A button held when the window opened: its release does nothing
func TestSettingsReleaseNeedsPress(t *testing.T) {
	gp := rawReader(t, DefaultConfig(), "")
	r := newPadRouter(gp.config.Gamepad, "a")
	for _, c := range []uint16{BTN_EAST, 0x13b, 0x13a} { // back, start, select
		if got := pressRaw(t, gp, r, c, false); got != ctlNone {
			t.Errorf("release of 0x%x with no press seen gave %v", c, got)
		}
	}
	// and a second release after one press does nothing either
	pressRaw(t, gp, r, BTN_EAST, true)
	pressRaw(t, gp, r, BTN_EAST, false)
	if got := pressRaw(t, gp, r, BTN_EAST, false); got != ctlNone {
		t.Errorf("a second release gave %v", got)
	}
}

// Raw mode: the d-pad still navigates; every other button comes out raw,
// the press button and the stick clicks too; no mouse, no combo
func TestRawReader(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.ToggleCombo = "select+start"
	gp := rawReader(t, cfg, "")
	if a := gp.handleButton(BTN_DPAD_DOWN, 1); a.Type != ActionNavigate || a.DY != 1 {
		t.Errorf("d-pad down: %+v, want navigate down", a)
	}
	gp.handleButton(BTN_DPAD_DOWN, 0)
	for _, c := range []uint16{BTN_SOUTH, BTN_THUMBL, BTN_THUMBR, BTN_TL2} {
		if a := gp.handleButton(c, 1); a.Type != ActionButton {
			t.Errorf("0x%x: %+v, want raw", c, a)
		}
		gp.handleButton(c, 0)
	}
	gp.handleButton(0x13a, 1)
	if a := gp.handleButton(0x13b, 1); a.Type != ActionButton {
		t.Errorf("select+start: %+v, want raw start, no combo", a)
	}
	if gp.config.Mouse.Enabled || gp.config.Gamepad.MouseStick != "right" {
		t.Errorf("mouse %v on %s, want off, left stick navigating", gp.config.Mouse.Enabled, gp.config.Gamepad.MouseStick)
	}
}

func keyBits(codes ...uint16) []byte {
	b := make([]byte, 96)
	for _, c := range codes {
		b[c/8] |= 1 << (c % 8)
	}
	return b
}

// The quiet re-read takes the pad as it is and fires nothing: a button let
// go while another reader had the pad is up, one held is down, a d-pad held
// navigates from now, one let go stops
func TestSyncQuiet(t *testing.T) {
	gp := NewGamepadReader(DefaultConfig())
	gp.initButtonMap()
	f, err := os.CreateTemp(t.TempDir(), "pad") // AnyButtonHeld needs an open pad
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	gp.fd = f
	gp.handleButton(BTN_SOUTH, 1)     // held before the grab, let go during it
	gp.handleButton(BTN_DPAD_LEFT, 1) // d-pad held before, let go during
	gp.syncQuietFrom(keyBits(BTN_EAST, BTN_DPAD_DOWN), map[uint16]int32{})
	if gp.btnHeld[BTN_SOUTH] || !gp.btnHeld[BTN_EAST] {
		t.Errorf("held: south %v, east %v; want up, down", gp.btnHeld[BTN_SOUTH], gp.btnHeld[BTN_EAST])
	}
	if gp.dpadX.Direction != 0 || gp.dpadY.Direction != 1 {
		t.Errorf("d-pad x %d, y %d; want 0, 1", gp.dpadX.Direction, gp.dpadY.Direction)
	}
	if !gp.AnyButtonHeld() {
		t.Error("east held, AnyButtonHeld false")
	}
	gp.syncQuietFrom(keyBits(), map[uint16]int32{})
	if gp.AnyButtonHeld() || gp.dpadY.Direction != 0 {
		t.Error("all up, still held")
	}
}

// The keyboard re-reads the pad once its last hold ends
func TestSyncAfterLastHold(t *testing.T) {
	l := newTestLoop(t)
	l.app.holds = 2
	l.app.unhold()
	l.app.applyToggle()
	if l.pad.syncs != 0 {
		t.Errorf("re-read with a hold left")
	}
	l.app.inputWake = make(chan struct{}, 1)
	l.app.unhold()
	select {
	case <-l.app.inputWake:
	default:
		t.Error("the last hold's end did not wake the input side")
	}
	l.app.applyToggle()
	l.app.applyToggle()
	if l.pad.syncs != 1 {
		t.Errorf("%d re-reads after the last hold, want 1", l.pad.syncs)
	}
}

func TestInfoCommand(t *testing.T) {
	user, _ := isolateConfig(t)
	for _, dev := range []string{"/dev/input/event7", "", "/dev/odd\tname\n"} {
		app := &App{wake: make(chan struct{}, 1), inputWake: make(chan struct{}, 1), padPath: dev}
		serveApp(t, app)
		_, got := ask(t, "info")
		f, err := parseInfo(got)
		if err != nil {
			t.Fatalf("device %q: %v (reply %q)", dev, err, got)
		}
		if f["load"] != "" || f["save"] != user || f["device"] != dev || f["monw"] != "0" || f["daemon"] != "false" {
			t.Errorf("device %q: info %q, want load \"\", save %q, monw 0, daemon false", dev, f, user)
		}
	}
	if f, _ := parseInfo((&App{mon: MonitorRect{W: 1920}, daemon: true}).info()); f["monw"] != "1920" || f["daemon"] != "true" {
		t.Errorf("monitor 1920, daemon: %q", f)
	}
	configSource.Path = "/etc/gamepad-osk/config"
	t.Cleanup(func() { configSource.Path = "" })
	if f, _ := parseInfo((&App{}).info()); f["load"] != "/etc/gamepad-osk/config" || f["save"] != user {
		t.Errorf("loaded from the system file: %q, want load it, save the user file", f)
	}
	if _, err := parseInfo("load=x"); err == nil {
		t.Error("an unquoted value was taken")
	}
}

// A button down at the re-read: its release does nothing (held Type must
// not type when the keyboard comes back)
func TestSyncQuietSwallowsRelease(t *testing.T) {
	gp := NewGamepadReader(DefaultConfig())
	gp.initButtonMap()
	gp.syncQuietFrom(keyBits(BTN_SOUTH, BTN_EAST), map[uint16]int32{})
	for _, c := range []uint16{BTN_SOUTH, BTN_EAST} {
		if a := gp.handleButton(c, 0); a.Type != ActionNone {
			t.Errorf("release of 0x%x after the re-read: %+v, want nothing", c, a)
		}
	}
	if a := gp.handleButton(BTN_SOUTH, 1); a.Type != ActionPressStart {
		t.Errorf("a new press after: %+v", a)
	}
}

// Sticks, hat and triggers are read too: a d-pad hat or stick held keeps
// navigating from now, LT held is down
func TestSyncQuietAxes(t *testing.T) {
	gp := NewGamepadReader(DefaultConfig())
	gp.initButtonMap()
	gp.axisRanges = map[uint16]axisRange{ABS_X: {-32768, 32767}, ABS_Z: {0, 255}}
	gp.syncQuietFrom(keyBits(), map[uint16]int32{ABS_HAT0Y: 1, ABS_X: 32767, ABS_Z: 255})
	if gp.dpadY.Direction != 1 || gp.navX.Direction != 1 || !gp.ltActive {
		t.Errorf("hat y %d, stick x %d, LT %v; want 1, 1, held", gp.dpadY.Direction, gp.navX.Direction, gp.ltActive)
	}
}

// The settings window's read at open: a d-pad held (hat or buttons) and a
// stick held do not move the focus; buttons held stay held; a new d-pad press
// moves
func TestRawOpenHeldDpad(t *testing.T) {
	gp := rawReader(t, DefaultConfig(), "")
	gp.axisRanges = map[uint16]axisRange{ABS_X: {-32768, 32767}}
	gp.openSyncFrom(keyBits(BTN_EAST, BTN_DPAD_LEFT), map[uint16]int32{ABS_HAT0Y: 1, ABS_X: 32767})
	if gp.dpadX.Direction != 0 || gp.dpadY.Direction != 0 || gp.navX.Direction != 0 {
		t.Errorf("held at open: d-pad x %d, y %d, stick x %d; want 0, 0, 0",
			gp.dpadX.Direction, gp.dpadY.Direction, gp.navX.Direction)
	}
	if !gp.btnHeld[BTN_EAST] {
		t.Error("east held at open is not held")
	}
	gp.handleAxis(ABS_HAT0Y, 0)
	gp.handleAxis(ABS_HAT0Y, 1)
	if gp.dpadY.Direction != 1 {
		t.Errorf("a new press after open: d-pad y %d, want 1", gp.dpadY.Direction)
	}
}

// Raw mode: the triggers do nothing
func TestRawTriggersQuiet(t *testing.T) {
	gp := rawReader(t, DefaultConfig(), "")
	gp.axisRanges = map[uint16]axisRange{ABS_Z: {0, 255}, ABS_RZ: {0, 255}}
	for _, ax := range []uint16{ABS_Z, ABS_RZ} {
		if a := gp.handleAxis(ax, 255); a.Type != ActionNone {
			t.Errorf("axis 0x%x pulled: %+v, want nothing", ax, a)
		}
	}
}

// The keyboard's pad path for IPC info: cleared when the pad goes, set again on reconnect
func TestPadPathFollowsPad(t *testing.T) {
	l := newTestLoop(t)
	l.pad.path = "/dev/input/event5"
	l.app.notePadPath()
	l.pad.fd, l.pad.path = -1, ""
	l.app.checkReconnect()
	if l.app.padPath != "" {
		t.Errorf("pad gone: path %q", l.app.padPath)
	}
	l.pad.reconnectOK, l.pad.path = true, "/dev/input/event9"
	l.advance(3000)
	l.app.checkReconnect()
	if l.app.padPath != "/dev/input/event9" {
		t.Errorf("after reconnect: path %q", l.app.padPath)
	}
	var gp GamepadReader
	gp.path = "/dev/input/event1"
	if gp.Path() != "" {
		t.Error("no fd, but a path")
	}
}

func TestEviocgbitKey(t *testing.T) {
	const ioRead, typ, nr, size = 2, 'E', 0x20 + 1, 96 // EV_KEY = 1
	if want := uint32(ioRead<<30 | size<<16 | typ<<8 | nr); eviocgbitKey96 != want {
		t.Errorf("EVIOCGBIT(EV_KEY, 96) = %#x, want %#x", eviocgbitKey96, want)
	}
}

// HasButton reads the device's button list at the place's code, after the swaps
func TestHasButton(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "pad")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	gp := rawReader(t, DefaultConfig(), "")
	gp.fd = f
	copy(gp.keyCaps[:], keyBits(BTN_SOUTH, BTN_EAST))
	if !gp.HasButton("a") || gp.HasButton("x") {
		t.Errorf("a %v x %v; want true, false", gp.HasButton("a"), gp.HasButton("x"))
	}
	copy(gp.keyCaps[:], keyBits(BTN_NORTH))
	gp.config.Gamepad.SwapXY = "true"
	if !gp.HasButton("x") {
		t.Error("swap_xy: x is on BTN_NORTH, which the pad has")
	}
	gp.fd = nil
	if gp.HasButton("x") {
		t.Error("no pad open, but a button")
	}
}

func TestChangeRowBy(t *testing.T) {
	c := DefaultConfig()
	c.Window.Opacity = 0.8
	changeRowBy(settingsRow1(t, "opacity"), &c, 1, 1)
	if c.Window.Opacity != 0.81 {
		t.Errorf("opacity fine step: %v, want 0.81", c.Window.Opacity)
	}
	c.Keys.RepeatDelayMs = 400
	changeRowBy(settingsRow1(t, "repeat_delay_ms"), &c, -1, 1)
	if c.Keys.RepeatDelayMs != 399 {
		t.Errorf("repeat delay fine step: %d, want 399", c.Keys.RepeatDelayMs)
	}
	c.Keys.RepeatDelayMs = 400
	changeRowBy(settingsRow1(t, "repeat_delay_ms"), &c, 1, 0)
	if c.Keys.RepeatDelayMs != 450 {
		t.Errorf("step 0 is the row's step: %d, want 450", c.Keys.RepeatDelayMs)
	}
	before := c.Theme.Name
	changeRowBy(settingsRow1(t, "theme"), &c, 1, 1)
	if c.Theme.Name == before {
		t.Error("a choice row did not step")
	}
}
