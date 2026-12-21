package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

// padWithEvents returns a reader over a regular file of evdev events.
// A pipe would hang: ReadEvents calls fd.Fd(), which makes it blocking.
func padWithEvents(t *testing.T, sensitivity int, evs ...[3]int32) *GamepadReader {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Mouse.Sensitivity = sensitivity
	gp := NewGamepadReader(cfg)
	gp.initButtonMap()
	f, err := os.CreateTemp(t.TempDir(), "pad")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	for _, ev := range evs {
		var buf [24]byte
		binary.LittleEndian.PutUint16(buf[16:], uint16(ev[0])) //nolint:gosec // G115: test values are small
		binary.LittleEndian.PutUint16(buf[18:], uint16(ev[1])) //nolint:gosec // G115: test values are small
		binary.LittleEndian.PutUint32(buf[20:], uint32(ev[2])) //nolint:gosec // G115: test values are small
		if _, err := f.Write(buf[:]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	gp.fd = f
	now := time.Unix(0, 0)
	gp.clock = func() time.Time { now = now.Add(mouseStep); return now } // one step per pass
	return gp
}

func mousePixels(t *testing.T, sensitivity int, push float64) int {
	t.Helper()
	return mouseTotal(t, sensitivity, push, 1)
}

func mouseTotal(t *testing.T, sensitivity int, push float64, n int) int {
	t.Helper()
	gp := padWithEvents(t, sensitivity, [3]int32{evdevEV_ABS, ABS_RX, int32(push * 32767)})
	total := 0
	for range n {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove {
				total += a.DX
			}
		}
	}
	return total
}

// Over many passes the pointer moves push * sensitivity per pass; the pixel fraction carries over
func TestMousePixelsPerPass(t *testing.T) {
	cases := []struct {
		sens int
		push float64
	}{
		{10, 1.0}, {10, 0.55}, {50, 1.0}, {50, 0.65}, {4, 0.55}, {2, 0.6}, {2, 0.4}, {1, 1.0}, {1, 0.9}, {1, 0.3},
	}
	const n = 100
	for _, c := range cases {
		got := mouseTotal(t, c.sens, c.push, n)
		norm := float64(int32(c.push*32767)) / 32767
		want := int(norm * float64(c.sens) * n)
		if got < want-1 || got > want+1 {
			t.Errorf("sensitivity %d push %.2f: %d px in %d passes, want %d (within 1)", c.sens, c.push, got, n, want)
		}
	}
}

// At the lowest settings any push past the deadzone moves the pointer within a few passes
func TestMouseLowSensitivityStillMoves(t *testing.T) {
	for _, sens := range []int{1, 2, 3} {
		for _, push := range []float64{0.3, 0.5, 0.75, 1.0} {
			if got := mouseTotal(t, sens, push, 10); got < 1 {
				t.Errorf("sensitivity %d push %.2f: moved %d px in 10 passes, want at least 1", sens, push, got)
			}
		}
	}
}

// The carried fraction ends when the stick returns to center: no drift.
func TestMouseNoDriftAfterRelease(t *testing.T) {
	gp := padWithEvents(t, 1, [3]int32{evdevEV_ABS, ABS_RX, 29490}, [3]int32{evdevEV_ABS, ABS_RX, 0})
	gp.ReadEvents() // both events: pushed, then centered
	if gp.mouseRemX != 0 {
		t.Errorf("fraction %v kept after the stick centered", gp.mouseRemX)
	}
	for range 10 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove && a.DX != 0 {
				t.Fatalf("moved %d px with the stick centered", a.DX)
			}
		}
	}
}

// The move grows with push and sensitivity
func TestMouseMonotonic(t *testing.T) {
	prev := -1
	for _, push := range []float64{0.3, 0.5, 0.75, 1.0} {
		first := mousePixels(t, 20, push)
		if first < prev {
			t.Errorf("push %.2f gave %d px, less than %d at a smaller push", push, first, prev)
		}
		prev = first
	}
	prev = -1
	for _, sens := range []int{1, 2, 5, 10, 25, 50} {
		first := mousePixels(t, sens, 1.0)
		if first < prev {
			t.Errorf("sensitivity %d gave %d px, less than %d at a lower setting", sens, first, prev)
		}
		prev = first
	}
}

// Nothing moves inside the deadzone or with the mouse off; a negative push moves the other way
func TestMouseDeadzoneDisabledAndSign(t *testing.T) {
	if first := mousePixels(t, 10, 0.1); first != 0 {
		t.Errorf("push inside the deadzone moved %d px", first)
	}
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, 32767})
	gp.config.Mouse.Enabled = false
	for _, a := range gp.ReadEvents() {
		if a.Type == ActionMouseMove {
			t.Errorf("mouse disabled but got a move %+v", a)
		}
	}
	pos := mousePixels(t, 10, 0.8)
	neg := mousePixels(t, 10, -0.8)
	if pos <= 0 || neg >= 0 || pos != -neg-1 && pos != -neg {
		t.Errorf("push +0.8 gave %d px, push -0.8 gave %d px, want opposite signs and the same size", pos, neg)
	}
}

// SetSensitivity changes the next pass at once
func TestMouseSetSensitivityTakesEffect(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, 32767})
	gp.ReadEvents()
	gp.SetSensitivity(30)
	var dx int
	for _, a := range gp.ReadEvents() {
		if a.Type == ActionMouseMove {
			dx = a.DX
		}
	}
	if dx != 30 {
		t.Errorf("after SetSensitivity(30) the next pass moved %d px, want 30", dx)
	}
}

// A centered axis keeps no leftover fraction while the other moves
func TestMouseNoDriftOneAxis(t *testing.T) {
	gp := padWithEvents(t, 1, [3]int32{evdevEV_ABS, ABS_RX, 29490}, [3]int32{evdevEV_ABS, ABS_RY, 29490})
	gp.ReadEvents() // X and Y pushed 90%: each keeps a 0.9 px fraction
	if gp.mouseRemX == 0 {
		t.Fatal("no fraction carried on X: the test setup is wrong")
	}
	more, err := os.CreateTemp(t.TempDir(), "pad")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = more.Close() })
	var buf [24]byte
	binary.LittleEndian.PutUint16(buf[16:], evdevEV_ABS)
	binary.LittleEndian.PutUint16(buf[18:], ABS_RX) // X back to center
	if _, err := more.Write(buf[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := more.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	gp.fd = more
	dx := 0
	for range 10 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove {
				dx += a.DX
			}
		}
	}
	if dx != 0 {
		t.Errorf("X centered, Y still pushed: X moved %d px", dx)
	}
}

// pushedPad is a reader with an axis held at push and a clock the test controls
func pushedPad(t *testing.T, sensitivity int, axis uint16, push float64) (*GamepadReader, *time.Time) {
	t.Helper()
	gp := padWithEvents(t, sensitivity, [3]int32{evdevEV_ABS, int32(axis), int32(push * 32767)})
	now := time.Unix(0, 0)
	gp.clock = func() time.Time { return now }
	return gp, &now
}

func passMove(gp *GamepadReader) (dx, dy int) {
	for _, a := range gp.ReadEvents() {
		if a.Type == ActionMouseMove {
			dx += a.DX
			dy += a.DY
		}
	}
	return dx, dy
}

// The pointer speed does not follow the poll rate: a held second moves the same at 4 ms and 16 ms polls
func TestMouseSpeedIgnoresPollRate(t *testing.T) {
	for _, every := range []time.Duration{4 * time.Millisecond, 16 * time.Millisecond, time.Second / 60} {
		for _, c := range []struct {
			sens int
			axis uint16
			push float64
		}{{10, ABS_RX, 1.0}, {10, ABS_RX, 0.5}, {1, ABS_RX, 0.3}, {50, ABS_RX, 0.8}, {10, ABS_RY, -0.7}, {50, ABS_RY, 1.0}} {
			gp, now := pushedPad(t, c.sens, c.axis, c.push)
			moved := func() int {
				dx, dy := passMove(gp)
				if c.axis == ABS_RY {
					return dy
				}
				return dx
			}
			total := moved() // the first pass: one step
			for elapsed := every; elapsed <= time.Second; elapsed += every {
				*now = now.Add(every)
				total += moved()
			}
			step := float64(int32(c.push*32767)) / 32767 * float64(c.sens)
			want := step * 61 // the first step, then 60 a second
			// up to half a step short (16 ms polls end at 992 ms), plus a pixel of rounding
			if d := float64(total) - want; d < -0.5*math.Abs(step)-1 || d > 0.5*math.Abs(step)+1 {
				t.Errorf("polled every %v, sensitivity %d axis %d push %.1f: %d px in 1 s, want %.0f",
					every, c.sens, c.axis, c.push, total, want)
			}
		}
	}
}

// A pass after a stall moves exactly maxMouseSteps (4) steps
func TestMouseStallDoesNotJump(t *testing.T) {
	if maxMouseSteps != 4 {
		t.Fatalf("maxMouseSteps is %v: check the stall values below", maxMouseSteps)
	}
	gp, now := pushedPad(t, 10, ABS_RX, 1.0)
	passMove(gp)
	*now = now.Add(time.Second)
	if dx, _ := passMove(gp); dx != 40 {
		t.Errorf("one pass after a 1 s stall moved %d px, want 4 steps (40)", dx)
	}
}

// Pushed again after centering, the first pass moves one step
func TestMouseRestartIsOneStep(t *testing.T) {
	gp, now := pushedPad(t, 10, ABS_RX, 1.0)
	passMove(gp)
	gp.mouseX = 0 // centered
	*now = now.Add(time.Second)
	passMove(gp)
	if !gp.mouseLast.IsZero() {
		t.Error("the last move time is kept while the stick is centered")
	}
	gp.mouseX = 1 // full push again, 2 s after the last move
	*now = now.Add(time.Second)
	if dx, _ := passMove(gp); dx != 10 {
		t.Errorf("first pass after a new push moved %d px, want one step (10)", dx)
	}
}

// [mouse] enabled = false turns off clicks, not other actions
func TestMouseOffDropsClicks(t *testing.T) {
	clickActions := []ActionType{ActionLeftClick, ActionLeftClickRelease, ActionRightClick, ActionRightClickRelease}
	for _, tc := range []struct {
		enabled   bool
		stick     string
		caps      uint16
		leftClick string
	}{
		{true, "right", BTN_THUMBL, "rb"}, {false, "right", BTN_THUMBL, "rb"},
		{true, "left", BTN_THUMBR, "rt"}, {false, "left", BTN_THUMBR, "rt"},
	} {
		enabled := tc.enabled
		cfg := DefaultConfig()
		cfg.Mouse.Enabled = enabled
		cfg.Gamepad.MouseStick = tc.stick
		cfg.Gamepad.Buttons.LeftClick = tc.leftClick
		cfg.Gamepad.Buttons.RightClick = "lt" // a trigger: the axis maps too
		cfg.Gamepad.Buttons.Shift = "lb"
		if tc.leftClick == "rt" {
			cfg.Gamepad.Buttons.Enter = "rb"
		}
		gp := NewGamepadReader(cfg)
		gp.initButtonMap()
		m := gp.actionMap
		clicks := 0
		for _, actions := range []map[uint16]ActionType{m.BtnPress, m.BtnRelease, m.AxisActions, m.AxisRelease} {
			for _, a := range actions {
				if slices.Contains(clickActions, a) {
					clicks++
				}
			}
		}
		want := map[bool]int{true: 8, false: 0}[enabled] // a click on a trigger: axis and button
		if tc.leftClick == "rt" && enabled {
			want = 10
		}
		if clicks != want {
			t.Errorf("%+v: %d click entries, want %d", tc, clicks, want)
		}
		if m.BtnPress[BTN_SOUTH] != ActionPress || m.BtnPress[BTN_EAST] != map[bool]ActionType{true: ActionCloseDown, false: ActionClose}[enabled] ||
			m.BtnPress[tc.caps] != ActionCapsToggle || m.BtnPress[BTN_TL] != ActionShiftOn {
			t.Errorf("enabled = %v: other actions changed: %v", enabled, m.BtnPress)
		}
	}
}

// With the mouse off, the click buttons and stick click take other actions; with it on the file clashes
func TestMouseOffFreesClickButtons(t *testing.T) {
	for _, tc := range []struct {
		stick           string
		mouse, caps     string
		mouseC, capsBtn uint16
	}{
		{"right", "r3", "l3", BTN_THUMBR, BTN_THUMBL},
		{"left", "l3", "r3", BTN_THUMBL, BTN_THUMBR},
	} {
		for _, enabled := range []bool{false, true} {
			cfg := DefaultConfig()
			cfg.Mouse.Enabled = enabled
			cfg.Gamepad.MouseStick = tc.stick
			b := &cfg.Gamepad.Buttons // left_click = rb, right_click = lb
			b.Enter, b.Backspace, b.Space = "rb", "lb", tc.mouse
			mine := *b
			issues := checkConfig(cfg)
			ValidateConfig(&cfg)
			name := fmt.Sprintf("mouse_stick %s, enabled %v", tc.stick, enabled)
			if enabled {
				if len(issues) != 1 || cfg.Gamepad.Buttons != DefaultConfig().Gamepad.Buttons {
					t.Errorf("%s: issues %q, buttons %+v; want one clash and the defaults", name, issues, cfg.Gamepad.Buttons)
				}
				continue
			}
			if issues != nil || cfg.Gamepad.Buttons != mine {
				t.Errorf("%s: issues %q, buttons %+v; want none and the file's buttons", name, issues, cfg.Gamepad.Buttons)
			}
			gp := NewGamepadReader(cfg)
			gp.initButtonMap()
			m := gp.actionMap
			for _, c := range []struct {
				what      string
				got, want ActionType
			}{
				{"rb", m.BtnPress[BTN_TR], ActionEnter},
				{"rb release", m.BtnRelease[BTN_TR], ActionEnterRelease},
				{"lb", m.BtnPress[BTN_TL], ActionBackspace},
				{"lb release", m.BtnRelease[BTN_TL], ActionBackspaceRelease},
				{tc.mouse, m.BtnPress[tc.mouseC], ActionSpace},
				{tc.mouse + " release", m.BtnRelease[tc.mouseC], ActionSpaceRelease},
				{tc.caps, m.BtnPress[tc.capsBtn], ActionCapsToggle},
				{"rt axis", m.AxisActions[ABS_RZ], ActionNone},
			} {
				if c.got != c.want {
					t.Errorf("%s: %s = %v, want %v", name, c.what, c.got, c.want)
				}
			}
			if a := gp.handleEvent(evdevEV_KEY, BTN_TR, 1); a.Type != ActionEnter {
				t.Errorf("%s: pressing rb sends %v, want enter", name, a.Type)
			}
			_ = gp.handleEvent(evdevEV_KEY, BTN_TR, 0)
		}
	}
}

// A trigger freed from a click takes its new action on the axis and button, with both releases
func TestMouseOffFreesTrigger(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Mouse.Enabled = false
	b := &cfg.Gamepad.Buttons
	b.LeftClick, b.RightClick, b.Enter, b.Shift = "rt", "lt", "rt", "lt"
	if issues := checkConfig(cfg); issues != nil {
		t.Fatalf("issues %q", issues)
	}
	gp := NewGamepadReader(cfg)
	gp.initButtonMap()
	m := gp.actionMap
	if m.AxisActions[ABS_RZ] != ActionEnter || m.AxisRelease[ABS_RZ] != ActionEnterRelease ||
		m.BtnPress[BTN_TR2] != ActionEnter || m.BtnRelease[BTN_TR2] != ActionEnterRelease {
		t.Errorf("rt: axis %v/%v, button %v/%v; want enter and its release",
			m.AxisActions[ABS_RZ], m.AxisRelease[ABS_RZ], m.BtnPress[BTN_TR2], m.BtnRelease[BTN_TR2])
	}
	if gp.shiftAxis != ABS_Z || m.AxisActions[ABS_Z] != ActionShiftOn {
		t.Errorf("lt: shift axis %v, action %v; want shift on ABS_Z", gp.shiftAxis, m.AxisActions[ABS_Z])
	}
}

// mousePush holds the mouse stick at push, deg degrees up from straight
// right, and returns the pixels moved in 30 passes (half a second)
func mousePush(t *testing.T, dz, push, deg float64) (dx, dy int) {
	t.Helper()
	r := deg * math.Pi / 180
	gp := padWithEvents(t, 10,
		[3]int32{evdevEV_ABS, ABS_RX, int32(push * math.Cos(r) * 32767)},
		[3]int32{evdevEV_ABS, ABS_RY, int32(-push * math.Sin(r) * 32767)})
	gp.config.Gamepad.Deadzone = dz
	for range 30 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove {
				dx += a.DX
				dy += a.DY
			}
		}
	}
	return dx, dy
}

// The pointer starts when one axis passes the deadzone, as it always has.
// Once it moves the other axis counts too, so a slant moves the way the
// stick points; an axis under 0.1 (or the deadzone, if smaller) is dropped,
// so a slight slant or thumb wobble still moves straight.
func TestMouseSlantDeadzone(t *testing.T) {
	for _, dz := range []float64{0.05, 0.25, 0.5, 0.65} {
		snap := math.Min(dz, 0.1)
		for _, push := range []float64{0.3, 0.7, 1} {
			for deg := 0.0; deg <= 90; deg += 5 {
				dx, dy := mousePush(t, dz, push, deg)
				x, y := push*math.Cos(deg*math.Pi/180), push*math.Sin(deg*math.Pi/180)
				if math.Max(x, y) < dz {
					if dx != 0 || dy != 0 {
						t.Errorf("dz %v, push %v at %v deg: moved %d,%d, want still", dz, push, deg, dx, dy)
					}
					continue
				}
				want := deg
				switch {
				case y < snap:
					want = 0
				case x < snap:
					want = 90
				}
				got := math.Atan2(float64(-dy), float64(dx)) * 180 / math.Pi
				if math.Abs(got-want) > 1 {
					t.Errorf("dz %v, push %v at %v deg: moved at %.1f deg, want %v", dz, push, deg, got, want)
				}
			}
		}
	}
}

// Rest, drift, small pushes and straight pushes with wobble move as before;
// where the pointer moved before it moves as fast.
func TestMouseSlantDeadzoneSpeed(t *testing.T) {
	for _, tc := range []struct {
		dz, push, deg float64
		dx, dy        int
	}{
		{0.25, 0.05, 0, 0, 0},
		{0.25, 0.24, 0, 0, 0},
		{0.25, 0.3, 45, 0, 0}, // drift 0.21 on each axis: still, as before
		{0.25, 0.3, 0, 90, 0},
		{0.25, 0.7, 45, 148, -148},
		{0.25, 1, 0, 300, 0},
		{0.25, 1, 8, 294, -41}, // was 297,0: the slant was dropped, the speed is the same
		{0.25, 1, 20, 281, -102},
		{0.25, 1, 45, 212, -212},
		{0.5, 1, 20, 264, -96}, // was 281,0
		{0.5, 0.7, 45, 0, 0},   // 0.495 on each axis: still, as before
		{0.5, 0.3, 0, 0, 0},
	} {
		if dx, dy := mousePush(t, tc.dz, tc.push, tc.deg); dx != tc.dx || dy != tc.dy {
			t.Errorf("dz %v, push %v at %v deg: %d,%d, want %d,%d", tc.dz, tc.push, tc.deg, dx, dy, tc.dx, tc.dy)
		}
	}
	for _, tc := range []struct {
		name   string
		rx, ry int32
		dx, dy int
	}{
		{"right, wobble up", 32767, -1638, 300, 0},
		{"up, wobble right", 1638, -32767, 0, -299},
		{"0.24 right, 0.09 up", 7864, -2949, 0, 0}, // no axis past 0.25
	} {
		gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, tc.rx}, [3]int32{evdevEV_ABS, ABS_RY, tc.ry})
		dx, dy := 0, 0
		for range 30 {
			for _, a := range gp.ReadEvents() {
				if a.Type == ActionMouseMove {
					dx += a.DX
					dy += a.DY
				}
			}
		}
		if dx != tc.dx || dy != tc.dy {
			t.Errorf("%s: %d,%d, want %d,%d", tc.name, dx, dy, tc.dx, tc.dy)
		}
	}
}

// Either axis event re-checks the whole push: Y alone is inside the
// deadzone, then X starts the pointer and Y counts with it
func TestMouseSlantDeadzoneEitherOrder(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RY, -6554}, [3]int32{evdevEV_ABS, ABS_RX, 29490}) // 0.2 up, 0.9 right
	dx, dy := 0, 0
	for range 30 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove {
				dx += a.DX
				dy += a.DY
			}
		}
	}
	if dx != 263 || dy != -58 {
		t.Errorf("0.2 up then 0.9 right: %d,%d, want 263,-58", dx, dy)
	}
}

// A lost pad drops the stick as read too: the next pad's first axis event
// is not paired with the old pad's other axis
func TestMouseRawResetOnDisconnect(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, 32767}, [3]int32{evdevEV_ABS, ABS_RY, -32767})
	gp.ReadEvents()
	if gp.mouseRawX == 0 || gp.mouseRawY == 0 {
		t.Fatalf("stick not read: %v,%v", gp.mouseRawX, gp.mouseRawY)
	}
	_ = gp.fd.Close()
	gp.ReadEvents()
	if gp.fd != nil {
		t.Fatal("closed pad not dropped")
	}
	if gp.mouseRawX != 0 || gp.mouseRawY != 0 || gp.mouseX != 0 || gp.mouseY != 0 {
		t.Errorf("after the pad is lost: raw %v,%v, push %v,%v", gp.mouseRawX, gp.mouseRawY, gp.mouseX, gp.mouseY)
	}
}

// The pointer's speed is the old per-axis one at every deadzone and curve:
// pixels in a second, measured on the code before slants kept their
// direction. Only the direction changed.
func TestMouseSlantSameSpeed(t *testing.T) {
	for _, tc := range []struct {
		dz    float64
		curve int
		push  float64
		deg   float64
		px    float64
	}{
		{0.25, 0, 1, 0, 600},
		{0.25, 0, 1, 8, 594},
		{0.25, 0, 1, 20, 599},
		{0.25, 0, 1, 45, 600},
		{0.25, 0, 0.7, 30, 419},
		{0.25, 0, 0.6, 37, 359},
		{0.25, 0, 0.9, 42, 540},
		{0.25, 0, 0.53, 20, 298},
		{0.25, 50, 1, 0, 600},
		{0.25, 50, 1, 8, 585},
		{0.25, 50, 1, 20, 599},
		{0.25, 50, 1, 45, 600},
		{0.25, 50, 0.7, 30, 274},
		{0.25, 50, 0.6, 37, 210},
		{0.25, 50, 0.9, 42, 464},
		{0.25, 50, 0.53, 20, 160},
		{0.25, 100, 1, 0, 600},
		{0.25, 100, 1, 8, 576},
		{0.25, 100, 1, 20, 599},
		{0.25, 100, 1, 45, 600},
		{0.25, 100, 0.7, 30, 129},
		{0.25, 100, 0.6, 37, 60},
		{0.25, 100, 0.9, 42, 390},
		{0.25, 100, 0.53, 20, 21},
		{0.5, 0, 1, 0, 600},
		{0.5, 0, 1, 8, 594},
		{0.5, 0, 1, 20, 563},
		{0.5, 0, 1, 45, 600},
		{0.5, 0, 0.7, 30, 363},
		{0.5, 0, 0.6, 37, 0},
		{0.5, 0, 0.9, 42, 540},
		{0.5, 0, 0.53, 20, 0},
		{0.5, 50, 1, 0, 600},
		{0.5, 50, 1, 8, 579},
		{0.5, 50, 1, 20, 485},
		{0.5, 50, 1, 45, 600},
		{0.5, 50, 0.7, 30, 184},
		{0.5, 50, 0.6, 37, 0},
		{0.5, 50, 0.9, 42, 423},
		{0.5, 50, 0.53, 20, 0},
		{0.5, 100, 1, 0, 600},
		{0.5, 100, 1, 8, 565},
		{0.5, 100, 1, 20, 407},
		{0.5, 100, 1, 45, 600},
		{0.5, 100, 0.7, 30, 5},
		{0.5, 100, 0.6, 37, 0},
		{0.5, 100, 0.9, 42, 307},
		{0.5, 100, 0.53, 20, 0},
		{0.65, 0, 1, 0, 600},
		{0.65, 0, 1, 8, 594},
		{0.65, 0, 1, 20, 563},
		{0.65, 0, 1, 45, 600},
		{0.65, 0, 0.7, 30, 0},
		{0.65, 0, 0.6, 37, 0},
		{0.65, 0, 0.9, 42, 401},
		{0.65, 0, 0.53, 20, 0},
		{0.65, 50, 1, 0, 600},
		{0.65, 50, 1, 8, 572},
		{0.65, 50, 1, 20, 451},
		{0.65, 50, 1, 45, 600},
		{0.65, 50, 0.7, 30, 0},
		{0.65, 50, 0.6, 37, 0},
		{0.65, 50, 0.9, 42, 200},
		{0.65, 50, 0.53, 20, 0},
		{0.65, 100, 1, 0, 600},
		{0.65, 100, 1, 8, 551},
		{0.65, 100, 1, 20, 340},
		{0.65, 100, 1, 45, 600},
		{0.65, 100, 0.7, 30, 0},
		{0.65, 100, 0.6, 37, 0},
		{0.65, 100, 0.9, 42, 0},
		{0.65, 100, 0.53, 20, 0},
	} {
		r := tc.deg * math.Pi / 180
		gp := padWithEvents(t, 10,
			[3]int32{evdevEV_ABS, ABS_RX, int32(tc.push * math.Cos(r) * 32767)},
			[3]int32{evdevEV_ABS, ABS_RY, int32(-tc.push * math.Sin(r) * 32767)})
		gp.config.Gamepad.Deadzone = tc.dz
		gp.config.Mouse.Curve = tc.curve
		dx, dy := 0, 0
		for range 60 {
			for _, a := range gp.ReadEvents() {
				if a.Type == ActionMouseMove {
					dx += a.DX
					dy += a.DY
				}
			}
		}
		if got := math.Hypot(float64(dx), float64(dy)); math.Abs(got-tc.px) > 2 {
			t.Errorf("dz %v, curve %d, push %v at %v deg: %.0f px, was %v", tc.dz, tc.curve, tc.push, tc.deg, got, tc.px)
		}
	}
}

// A stick resting off center on a diagonal leaves the pad idle: no move
// pending, so the loop does not poll fast for it
func TestMouseRestDriftIdle(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, 6950}, [3]int32{evdevEV_ABS, ABS_RY, -6950}) // 0.21 each
	gp.ReadEvents()
	if gp.mouseX != 0 || gp.mouseY != 0 || gp.NeedsPolling() {
		t.Errorf("rest drift 0.21,0.21: mouse %v,%v, polling %v", gp.mouseX, gp.mouseY, gp.NeedsPolling())
	}
}
