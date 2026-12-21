package main

import (
	"slices"
	"testing"
	"time"
)

var padT0 = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func padAt(ms int) time.Time { return padT0.Add(time.Duration(ms) * time.Millisecond) }

func TestPadTestBackHold(t *testing.T) {
	g := DefaultConfig().Gamepad
	pt := newPadTest(g, "b")
	b := uint16(BTN_EAST)
	if l, h, n := pt.tick(padAt(0)); l || h || !n.IsZero() {
		t.Fatalf("nothing held: leave %v hint %v next %v", l, h, n)
	}
	if pt.button(b, true, padAt(0)) {
		t.Fatal("B's press left")
	}
	for _, c := range []struct {
		ms          int
		leave, hint bool
		next        int // -1: none
	}{
		{0, false, false, 500}, {499, false, false, 500}, {500, false, true, 2000},
		{1999, false, true, 2000}, {2000, true, false, -1}, {2500, true, false, -1},
	} {
		l, h, n := pt.tick(padAt(c.ms))
		want := time.Time{}
		if c.next >= 0 {
			want = padAt(c.next)
		}
		if l != c.leave || h != c.hint || !n.Equal(want) {
			t.Errorf("at %d ms: leave %v hint %v next %v, want %v %v %v", c.ms, l, h, n, c.leave, c.hint, want)
		}
	}
	// a second press while held does not restart the hold
	pt.button(b, true, padAt(1500))
	if l, _, _ := pt.tick(padAt(2000)); !l {
		t.Error("a repeated press restarted the hold")
	}
	// a release before 2 s starts over
	pt.reset()
	pt.button(b, true, padAt(0))
	pt.button(b, false, padAt(1900))
	if l, h, n := pt.tick(padAt(2100)); l || h || !n.IsZero() {
		t.Errorf("after the release: leave %v hint %v next %v", l, h, n)
	}
	pt.button(b, true, padAt(3000))
	if l, _, _ := pt.tick(padAt(4999)); l {
		t.Error("left before 2 s of the new hold")
	}
	if l, _, _ := pt.tick(padAt(5000)); !l {
		t.Error("did not leave after 2 s of the new hold")
	}
	// reset forgets the hold
	pt.reset()
	if l, h, _ := pt.tick(padAt(9000)); l || h {
		t.Error("reset kept the hold")
	}
	var none *padTest
	none.reset() // no pad: nothing to forget
}

// The leave hold is mode_hold_ms
func TestPadTestLeaveHoldFollowsConfig(t *testing.T) {
	g := DefaultConfig().Gamepad
	g.ModeHoldMs = 3500
	pt := newPadTest(g, "b")
	pt.button(BTN_EAST, true, padAt(0))
	if l, h, n := pt.tick(padAt(2000)); l || !h || !n.Equal(padAt(3500)) {
		t.Errorf("at 2 s of 3.5: leave %v hint %v next %v", l, h, n)
	}
	if l, _, _ := pt.tick(padAt(3499)); l {
		t.Error("left at 3499 ms of 3500")
	}
	if l, _, _ := pt.tick(padAt(3500)); !l {
		t.Error("did not leave at 3500 ms")
	}
}

// The back place follows the router: a when Type is on b
func TestPadTestBackPlace(t *testing.T) {
	g := DefaultConfig().Gamepad
	pt := newPadTest(g, "a")
	pt.button(BTN_EAST, true, padAt(0))
	if l, h, _ := pt.tick(padAt(2500)); l || h {
		t.Error("B held left with back on a")
	}
	pt.button(BTN_SOUTH, true, padAt(0))
	if l, _, _ := pt.tick(padAt(2000)); !l {
		t.Error("A held 2 s did not leave with back on a")
	}
	// swap_ab trades the codes: the east code is the a place
	g.SwapAB = "true"
	pt = newPadTest(g, "b")
	pt.button(BTN_SOUTH, true, padAt(0))
	if l, _, _ := pt.tick(padAt(2000)); !l {
		t.Error("swap_ab: the b place's code did not run the hold")
	}
}

func TestPadTestShoulders(t *testing.T) {
	pt := newPadTest(DefaultConfig().Gamepad, "b")
	if pt.button(BTN_TL, true, padAt(0)) {
		t.Error("LB alone left")
	}
	if pt.button(BTN_TL, false, padAt(10)) || pt.button(BTN_TR, true, padAt(20)) {
		t.Error("RB after LB's release left")
	}
	if !pt.button(BTN_TL, true, padAt(30)) {
		t.Error("LB with RB held did not leave")
	}
	pt.reset()
	if pt.button(BTN_TL, true, padAt(40)) {
		t.Error("RB held before the reset counted")
	}
	if pt.button(BTN_SOUTH, true, padAt(50)) {
		t.Error("another button left")
	}
	if pt.button(BTN_TR, false, padAt(60)) {
		t.Error("a release left")
	}
}

func liveReader(t *testing.T, mod func(*Config)) *GamepadReader {
	t.Helper()
	cfg := DefaultConfig()
	if mod != nil {
		mod(&cfg)
	}
	gp := newSettingsReader(cfg)
	gp.hasAxis = map[uint16]bool{ABS_X: true, ABS_Y: true, ABS_RX: true, ABS_RY: true, ABS_Z: true, ABS_RZ: true}
	return gp
}

func heldPlaces(p padLive) []string {
	var out []string
	for _, n := range livePlaces {
		if p.isHeld(n) {
			out = append(out, n)
		}
	}
	return out
}

func TestLiveButtons(t *testing.T) {
	codes := map[string]uint16{"a": BTN_SOUTH, "b": BTN_EAST, "x": BTN_WEST, "y": BTN_NORTH, "lb": BTN_TL, "rb": BTN_TR,
		"l3": BTN_THUMBL, "r3": BTN_THUMBR, "select": 0x13a, "start": 0x13b, "guide": btnMode,
		"lt": BTN_TL2, "rt": BTN_TR2, "dpad_up": BTN_DPAD_UP, "dpad_down": BTN_DPAD_DOWN,
		"dpad_left": BTN_DPAD_LEFT, "dpad_right": BTN_DPAD_RIGHT}
	for _, place := range livePlaces {
		gp := liveReader(t, nil)
		gp.btnHeld[codes[place]] = true
		if got := heldPlaces(gp.live()); !slices.Equal(got, []string{place}) {
			t.Errorf("%s's code lit %v", place, got)
		}
	}
	// the hat lights the d-pad
	for _, c := range []struct {
		axis  uint16
		v     int32
		place string
	}{{ABS_HAT0Y, -1, "dpad_up"}, {ABS_HAT0Y, 1, "dpad_down"}, {ABS_HAT0X, -1, "dpad_left"}, {ABS_HAT0X, 1, "dpad_right"}} {
		gp := liveReader(t, nil)
		gp.axisState[c.axis] = c.v
		if got := heldPlaces(gp.live()); !slices.Equal(got, []string{c.place}) {
			t.Errorf("hat %d=%d lit %v", c.axis, c.v, got)
		}
	}
	// the driver fixes: the code lights its place, as the router reads it
	gp := liveReader(t, func(c *Config) { c.Gamepad.SwapXY, c.Gamepad.SwapAB = "true", "true" })
	gp.btnHeld[BTN_NORTH] = true
	gp.btnHeld[BTN_SOUTH] = true
	if got := heldPlaces(gp.live()); !slices.Equal(got, []string{"b", "x"}) {
		t.Errorf("swapped: north and south lit %v, want b and x", got)
	}
}

func TestLiveSticksAndTriggers(t *testing.T) {
	gp := liveReader(t, nil)
	gp.axisState[ABS_X], gp.axisState[ABS_Y] = 32767, -32768
	gp.axisState[ABS_RX], gp.axisState[ABS_RY] = 0, 16384
	gp.axisState[ABS_Z], gp.axisState[ABS_RZ] = 0, 128
	p := gp.live()
	if p.lx != 1 || p.ly != -1 || p.rx != 0 || p.ry != 0.5 {
		t.Errorf("sticks %v %v %v %v", p.lx, p.ly, p.rx, p.ry)
	}
	if p.lt != 0 || p.rt != 0.5 {
		t.Errorf("triggers %v %v, want 0 0.5", p.lt, p.rt)
	}
	if got := heldPlaces(p); !slices.Equal(got, []string{"rt"}) {
		t.Errorf("half a trigger lit %v, want rt", got)
	}
	gp.axisState[ABS_RZ] = 70 // under 30 %
	if p := gp.live(); p.isHeld("rt") || p.rt != 0.27 {
		t.Errorf("a light pull: rt %v held %v", p.rt, p.isHeld("rt"))
	}
	// a digital trigger is all or nothing
	gp.btnHeld[BTN_TL2] = true
	if p := gp.live(); p.lt != 1 || !p.isHeld("lt") {
		t.Errorf("digital LT: %v", p.lt)
	}
	// no trigger axis: no pull from a stale value
	gp = liveReader(t, nil)
	delete(gp.hasAxis, ABS_Z)
	gp.axisState[ABS_Z] = 255
	if p := gp.live(); p.lt != 0 {
		t.Errorf("no ABS_Z: lt %v", p.lt)
	}
}

// On a DInput layout Z and RZ are the right stick, not triggers
func TestLiveDInput(t *testing.T) {
	gp := liveReader(t, nil)
	gp.hasAxis = map[uint16]bool{ABS_X: true, ABS_Y: true, ABS_Z: true, ABS_RZ: true}
	gp.axisRanges[ABS_Z], gp.axisRanges[ABS_RZ] = axisRange{0, 255}, axisRange{0, 255}
	gp.detectLayout()
	if !gp.dinputLayout {
		t.Fatal("not a DInput layout")
	}
	gp.axisState[ABS_Z], gp.axisState[ABS_RZ] = 255, 0
	p := gp.live()
	if p.rx != 1 || p.ry != -1 {
		t.Errorf("right stick %v %v, want 1 -1", p.rx, p.ry)
	}
	if p.lt != 0 || p.rt != 0 || p.isHeld("lt") || p.isHeld("rt") {
		t.Errorf("Z/RZ read as triggers: %v %v", p.lt, p.rt)
	}
}

func TestPadTestPageState(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	for range pageTest {
		s.apply(keyInput(sdlkTab, 0))
	}
	if s.page != pageTest || pageLabels[pageTest] != "Pad Test" {
		t.Fatalf("Tab x%d: page %d", pageTest, s.page)
	}
	before := s.cfg
	// the computer's keys: none of them changes a row, nothing panics
	for _, k := range []uint32{sdlkUp, sdlkDown, sdlkLeft, sdlkRight, sdlkReturn, sdlkSpace} {
		s.apply(keyInput(k, 0))
	}
	if s.focus[pageTest] != 0 {
		t.Errorf("Up and Down on a page with no rows set its focus to %d", s.focus[pageTest])
	}
	// the pad's controls are tested, not acted on
	for _, in := range []settingsInput{{ctl: ctlConfirm, pad: true}, {ctl: ctlBack, pad: true}, {ctl: ctlNextPage, pad: true},
		{ctl: ctlPrevPage, pad: true}, {ctl: ctlSave, pad: true}, {dx: 1, pad: true}, {dy: 1, pad: true}} {
		s.apply(in)
		if s.page != pageTest || s.closing || s.dialog != nil {
			t.Fatalf("pad input %+v acted: page %d closing %v dialog %v", in, s.page, s.closing, s.dialog)
		}
	}
	if configChanges(before, s.cfg) != nil {
		t.Errorf("the test page changed the config")
	}
	s.apply(settingsInput{ctl: ctlLeaveTest, pad: true})
	if s.page != pageButtons {
		t.Errorf("leave: page %d, want Buttons", s.page)
	}
	// a stale leave elsewhere does nothing
	s.page = pageLook
	s.apply(settingsInput{ctl: ctlLeaveTest, pad: true})
	if s.page != pageLook {
		t.Errorf("a leave on Look moved to %d", s.page)
	}
	// Esc on the test goes back too, not to Close
	s.page = pageTest
	s.apply(keyInput(sdlkEscape, 0))
	if s.page != pageButtons || s.closing || s.dialog != nil {
		t.Errorf("Esc: page %d closing %v", s.page, s.closing)
	}
	// Tab wraps past the test
	s.page = pageTest
	s.apply(keyInput(sdlkTab, 0))
	if s.page != pageLook {
		t.Errorf("Tab from the test: page %d", s.page)
	}
	// a dialog over the test takes the pad as before
	s.page = pageTest
	s.cfg.Theme.Name = "nord"
	s.requestClose()
	if s.dialog == nil {
		t.Fatal("no Unsaved dialog")
	}
	s.apply(settingsInput{ctl: ctlBack, pad: true})
	if s.dialog != nil {
		t.Error("the pad's back did not answer the dialog")
	}
}

func TestTestFooterAndHint(t *testing.T) {
	f := testFooter("b", true, 2000)
	if len(f) != 2 || f[0].places[0] != "b" || f[0].text != "Hold 2 s: Back" || !slices.Equal(f[1].places, []string{"lb", "rb"}) {
		t.Errorf("pad footer %+v", f)
	}
	for ms, want := range map[int]string{2500: "Hold 2.5 s: Back", 5000: "Hold 5 s: Back", 3250: "Hold 3.3 s: Back"} {
		if got := testFooter("b", true, ms)[0].text; got != want {
			t.Errorf("mode_hold_ms %d: footer %q, want %q", ms, got, want)
		}
	}
	if f := testFooter("a", false, 2000); len(f) != 2 || !f[0].keys || f[0].places[0] != "Esc" {
		t.Errorf("keys footer %+v", f)
	}
	if h := testHintText(GetControllerProfile(ProfilePS4), "b"); h != "Keep Holding ○: Leave the Test" {
		t.Errorf("hint %q", h)
	}
}

func TestTestLines(t *testing.T) {
	p := GetControllerProfile(ProfileXbox)
	live := padLive{lx: 0.8, ly: -0.3, rt: 0.5}
	live.held = 1<<0 | 1<<4 | 1<<13 // a, lb, dpad_up
	l := testLines(p, live)
	if !slices.Equal(l[0], []string{"Left Stick", "0.80", "-0.30", "", "Right Stick", "0.00", "0.00"}) {
		t.Errorf("sticks %q", l[0])
	}
	if !slices.Equal(l[1], []string{"LT", "0 %", "", "RT", "50 %"}) {
		t.Errorf("triggers %q", l[1])
	}
	if !slices.Equal(l[2], []string{"Held:", "A", "LB", "Up"}) {
		t.Errorf("held %q", l[2])
	}
	if l := testLines(p, padLive{}); !slices.Equal(l[2], []string{"Nothing Held"}) {
		t.Errorf("nothing held %q", l[2])
	}
}

// The picture and its text fit the page at every window size
func TestLayoutPadTest(t *testing.T) {
	for _, h := range []int32{500, 650, 900, 1300, 2100} {
		u, w, wh := settingsSize(h*16/9, h)
		l := layoutSettings(w, wh, u, len(pageLabels))
		first := l.rows[0]
		area := irect{first.X, first.Y, first.W, l.footer.Y - l.pad - first.Y}
		pl := layoutPadTest(area, u)
		pic := irect{int32(pl.ox), int32(pl.oy), pl.picW, pl.picH}
		boxes := append([]irect{pl.header, pic, pl.hint}, pl.lines[:]...)
		for i, b := range boxes {
			if !area.contains(b) {
				t.Errorf("height %d: box %d %v outside %v", h, i, b, area)
			}
			for j := i + 1; j < len(boxes); j++ {
				if b.overlaps(boxes[j]) {
					t.Errorf("height %d: boxes %d and %d overlap", h, i, j)
				}
			}
		}
		if pl.scale < 1 {
			t.Errorf("height %d: picture scale %.2f, smaller than the mockup", h, pl.scale)
		}
	}
}

// A stick a hair below center reads 0.00, not -0.00; an axis not read yet is at rest
func TestLiveRest(t *testing.T) {
	gp := liveReader(t, nil)
	gp.axisState[ABS_X] = -100 // -0.003
	p := gp.live()
	if l := testLines(GetControllerProfile(ProfileXbox), p); l[0][1] != "0.00" {
		t.Errorf("a hair left of center reads %q", l[0][1])
	}
	gp = liveReader(t, nil)
	gp.axisRanges[ABS_RX], gp.axisRanges[ABS_RY] = axisRange{0, 255}, axisRange{0, 255}
	delete(gp.axisState, ABS_RX)
	delete(gp.axisState, ABS_RY)
	if p := gp.live(); p.rx != 0 || p.ry != 0 {
		t.Errorf("a 0..255 stick not read yet: %v %v, want at rest", p.rx, p.ry)
	}
}

// The page lights the nav stick past the circle navDirs reads and the mouse
// stick past the square setMouse reads
func TestPastDeadzone(t *testing.T) {
	for _, c := range []struct {
		x, y     float64
		nav, box bool
	}{{0, 0, false, false}, {0.2, 0.2, true, false}, {0.24, 0, false, false}, {0.26, 0, true, true},
		{0, -0.3, true, true}, {0.1, 0.1, false, false}, {0.3, 0.3, true, true}} {
		if got := pastDeadzoneCircle(c.x, c.y, 0.25); got != c.nav {
			t.Errorf("nav (%v, %v): %v, want %v", c.x, c.y, got, c.nav)
		}
		if got := navDirs(c.x, c.y, 0.25, [2]int{}) != [2]int{}; got != c.nav {
			t.Errorf("nav (%v, %v): the app reads %v, the page %v", c.x, c.y, got, c.nav)
		}
		if got := pastDeadzoneBox(c.x, c.y, 0.25); got != c.box {
			t.Errorf("mouse (%v, %v): %v, want %v", c.x, c.y, got, c.box)
		}
		gp := newTestGamepad()
		gp.mouseRawX, gp.mouseRawY = c.x, c.y
		gp.setMouse(0.25)
		if got := gp.mouseX != 0 || gp.mouseY != 0; got != c.box {
			t.Errorf("mouse (%v, %v): the app moves %v, the page %v", c.x, c.y, got, c.box)
		}
	}
}

// The page draws the circle on the stick the keyboard navigates with
func TestNavStickPlace(t *testing.T) {
	for _, mouse := range []string{"right", "left"} {
		gp := NewGamepadReader(func() Config { c := DefaultConfig(); c.Gamepad.MouseStick = mouse; return c }())
		want := "l3"
		if gp.navAxisX != ABS_X {
			want = "r3"
		}
		if got := navStickPlace(mouse); got != want {
			t.Errorf("mouse_stick %s: %s, want %s", mouse, got, want)
		}
	}
}
