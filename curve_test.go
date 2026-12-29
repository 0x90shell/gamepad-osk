package main

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// Curve 0 is linear, full tilt is unchanged, a small tilt gets slower the stronger the curve
func TestMouseCurve(t *testing.T) {
	dz := 0.25
	for _, m := range []float64{0.3, 0.5, 1, 1.4} {
		if got := mouseCurve(m, dz, 0); got != m {
			t.Errorf("curve 0, m=%.2f: got %v, want exactly %v", m, got, m)
		}
	}
	for _, c := range []int{30, 100} {
		if got := mouseCurve(1, dz, c); math.Abs(got-1) > 1e-9 {
			t.Errorf("curve %d at full tilt: got %.3f, want 1", c, got)
		}
	}
	lin, mild, strong := mouseCurve(0.35, dz, 0), mouseCurve(0.35, dz, 30), mouseCurve(0.35, dz, 100)
	if !(strong < mild && mild < lin) {
		t.Errorf("small tilt not slowed: off=%.3f mild=%.3f strong=%.3f", lin, mild, strong)
	}
	if got := mouseCurve(dz, dz, 100); got != 0 {
		t.Errorf("curve 100 at the deadzone edge: %.3f, want 0", got)
	}
	prev := 0.0
	for m := dz; m <= 1; m += 0.01 {
		v := mouseCurve(m, dz, 50)
		if v < prev {
			t.Fatalf("not monotonic at m=%.2f", m)
		}
		prev = v
	}
}

// The nav factor is 1 with curve 0 and at full tilt, 0.2 at least
func TestNavCurveFactor(t *testing.T) {
	for _, tilt := range []float64{0, 0.3, 1} {
		if f := navCurveFactor(tilt, 0); f != 1 {
			t.Errorf("curve 0, tilt %.1f: factor %.2f, want 1", tilt, f)
		}
	}
	if f := navCurveFactor(1, 100); math.Abs(f-1) > 1e-9 {
		t.Errorf("full tilt: factor %.2f, want 1", f)
	}
	if f := navCurveFactor(0, 100); f != 0.2 {
		t.Errorf("smallest factor %.2f, want 0.2", f)
	}
	if f := navCurveFactor(0.5, 100); math.Abs(f-0.25) > 1e-9 {
		t.Errorf("tilt 0.5 at nav_curve 100: factor %.3f, want 0.25 (the square of the tilt)", f)
	}
	if a, b := navCurveFactor(0.3, 30), navCurveFactor(0.3, 100); !(b < a && a < 1) {
		t.Errorf("tilt 0.3: factor %.2f (30) and %.2f (100), want 100 < 30 < 1", a, b)
	}
}

// curveTotal is the X pixels moved over 100 passes at the given push and curve
func curveTotal(t *testing.T, curve int, push float64) int {
	t.Helper()
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, int32(push * 32767)})
	gp.config.Mouse.Curve = curve
	total := 0
	for range 100 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove {
				total += a.DX
			}
		}
	}
	return total
}

// Curve 100 moves a half tilt clearly less than curve 0, full tilt the same
func TestMouseStepCurve(t *testing.T) {
	if off, on := curveTotal(t, 0, 0.5), curveTotal(t, 100, 0.5); on*3 > off {
		t.Errorf("half tilt: %d px with curve 100, %d with curve 0; want under a third", on, off)
	}
	if off, on := curveTotal(t, 0, 1), curveTotal(t, 100, 1); off-on > 1 || on-off > 1 {
		t.Errorf("full tilt: %d px with curve 100, %d with curve 0; want the same", on, off)
	}
}

// With curve 0 a diagonal push moves both axes as before
func TestMouseCurveOffKeepsDiagonal(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_RX, 26000}, [3]int32{evdevEV_ABS, ABS_RY, 26000})
	dx, dy := 0, 0
	for range 100 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionMouseMove {
				dx += a.DX
				dy += a.DY
			}
		}
	}
	push := 26000.0
	want := int(push / 32767 * 10 * 100)
	if dx < want-1 || dx > want+1 || dy < want-1 || dy > want+1 {
		t.Errorf("diagonal with curve 0: %d, %d px, want %d each", dx, dy, want)
	}
}

// The nav stick records its tilt past the deadzone, the d-pad does not
func TestNavStickTilt(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, int32(gp0NavX()), 19660} /* 0.6 */)
	gp.ReadEvents()
	want := stickTilt(0.6, gp.config.Gamepad.Deadzone)
	if math.Abs(gp.navX.Tilt-want) > 0.01 {
		t.Errorf("nav X tilt %.3f, want %.3f", gp.navX.Tilt, want)
	}
	if gp.dpadX.Tilt != 0 {
		t.Errorf("d-pad tilt %.3f, want 0", gp.dpadX.Tilt)
	} // a slant tilts both axes by its push from the center
	gp.navRawX, gp.navRawY = 0.6, 0.3
	gp.judgeNav(gp.config.Gamepad.Deadzone)
	want = stickTilt(math.Hypot(0.6, 0.3), gp.config.Gamepad.Deadzone)
	if math.Abs(gp.navX.Tilt-want) > 0.001 || gp.navY.Tilt != gp.navX.Tilt {
		t.Errorf("slant tilt %.3f %.3f, want %.3f", gp.navX.Tilt, gp.navY.Tilt, want)
	}
}

func gp0NavX() uint16 {
	gp := NewGamepadReader(DefaultConfig())
	gp.initButtonMap()
	return gp.navAxisX
}

// Both settings survive a write and a read
func TestCurveRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Mouse.Curve != 0 || cfg.Gamepad.NavCurve != 0 {
		t.Fatalf("defaults curve %d nav_curve %d, want 0 and 0", cfg.Mouse.Curve, cfg.Gamepad.NavCurve)
	}
	cfg.Mouse.Curve, cfg.Gamepad.NavCurve = 70, 25
	var buf strings.Builder
	if err := writeINI(&buf, cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "curve = 70") || !strings.Contains(buf.String(), "nav_curve = 25") {
		t.Errorf("written config lacks the settings:\n%s", buf.String())
	}
	got := DefaultConfig()
	if err := parseINI(strings.NewReader(buf.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mouse.Curve != 70 || got.Gamepad.NavCurve != 25 {
		t.Errorf("read back curve %d nav_curve %d, want 70 and 25", got.Mouse.Curve, got.Gamepad.NavCurve)
	}
}

// nav_curve slows the stick on a small tilt, never the d-pad
func TestNavInterval(t *testing.T) {
	gp := NewGamepadReader(DefaultConfig())
	n := &NavAxis{Tilt: 0.1}
	base := n.RepeatInterval()
	if got := gp.navInterval(n, true); got != base {
		t.Errorf("nav_curve 0: stick interval %v, want %v", got, base)
	}
	gp.config.Gamepad.NavCurve = 100
	if got := gp.navInterval(n, true); got <= base {
		t.Errorf("nav_curve 100, small tilt: stick interval %v, want longer than %v", got, base)
	}
	if got := gp.navInterval(&NavAxis{}, false); got != base {
		t.Errorf("nav_curve 100: d-pad interval %v, want %v", got, base)
	}
	if got := gp.navInterval(&NavAxis{Tilt: 1}, true); got != base {
		t.Errorf("nav_curve 100, full tilt: stick interval %v, want %v", got, base)
	}
}

// A deadzone of 1 gives tilt 0, not a division by zero
func TestStickTiltFullDeadzone(t *testing.T) {
	for _, m := range []float64{0, 0.5, 1} {
		if got := stickTilt(m, 1); got != 0 {
			t.Errorf("deadzone 1, m=%.1f: tilt %v, want 0", m, got)
		}
	}
}

// A held direction's moves are marked: the first one is a push, the rest repeats
func TestNavRepeatMarked(t *testing.T) {
	gp := padWithEvents(t, 10, [3]int32{evdevEV_ABS, ABS_HAT0Y, 1})
	var got []bool
	for range 3 {
		for _, a := range gp.ReadEvents() {
			if a.Type == ActionNavigate && a.DY == 1 {
				got = append(got, a.Repeat)
			}
		}
		gp.dpadY.LastMove = gp.dpadY.LastMove.Add(-time.Second) // the next repeat is due
	}
	if !slices.Equal(got, []bool{false, true, true}) {
		t.Errorf("repeats %v, want a push and two repeats", got)
	}
}
