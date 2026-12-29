package main

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// The window gets the keyboard's --config, --device and --verbose, through setsid -f
// when there is one; SDL variables and the hidden start stay out
func TestSettingsLaunch(t *testing.T) {
	env := []string{"HOME=/h", "SDL_VIDEODRIVER=x11", "SDL_APP_ID=gamepad-osk", startHiddenEnv + "=1", "WAYLAND_DISPLAY=w"}
	l := newSettingsLaunch("/bin/osk", "/c/config", "/dev/input/event7", "/usr/bin/setsid", true, env)
	want := []string{"/usr/bin/setsid", "-f", "/bin/osk", "--settings", "--config", "/c/config", "--device", "/dev/input/event7", "--verbose"}
	if !slices.Equal(l.argv, want) {
		t.Errorf("argv %q, want %q", l.argv, want)
	}
	if !slices.Equal(l.env, []string{"HOME=/h", "WAYLAND_DISPLAY=w"}) {
		t.Errorf("env %q, want HOME and WAYLAND_DISPLAY only", l.env)
	}
	if env[1] != "SDL_VIDEODRIVER=x11" {
		t.Error("the keyboard's own environment changed")
	}
	l = newSettingsLaunch("/bin/osk", "", "", "", false, env)
	if !slices.Equal(l.argv, []string{"/bin/osk", "--settings"}) {
		t.Errorf("no setsid, no flags: argv %q", l.argv)
	}
}

// themeHoldApp is a shown keyboard on a fake clock with the cursor on Theme,
// recording the settings starts and counting theme changes in its cycles
func themeHoldApp(t *testing.T, ms int) (*App, *time.Time, *[]settingsLaunch, *int) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Gamepad.ModeHoldMs = ms
	cfg.Gamepad.LongPressMs = 200 // not Theme's: an accent's or Super's
	now := time.Unix(1000, 0)
	app := &App{config: cfg, visible: true, kb: NewKeyboardState(LayoutQWERTY), rend: &Renderer{}}
	app.now = func() time.Time { return now }
	app.kb.now = app.clock
	var started []settingsLaunch
	app.settings = &settingsLaunch{argv: []string{"/bin/osk", "--settings"}}
	app.startSettings = func(l settingsLaunch) error { started = append(started, l); return nil }
	cursorOn(t, app.kb, themeKeyLabel)
	cycles := 0
	app.kb.OnThemeCycle = func() { cycles++ }
	app.kb.OnThemeCycleReverse = func() { cycles++ }
	return app, &now, &started, &cycles
}

// A hold on Theme opens the settings window once and its release leaves the
// theme as it was; a tap changes the theme and opens nothing; Shift held too
func TestThemeHoldOpensSettings(t *testing.T) {
	for _, shift := range []bool{false, true} {
		app, now, started, cycles := themeHoldApp(t, 500)
		app.kb.ShiftActive = shift
		app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
		*now = now.Add(499 * time.Millisecond)
		app.checkTimers()
		if len(*started) != 0 {
			t.Fatalf("Shift %v: opened at 499 ms of 500", shift)
		}
		*now = now.Add(time.Millisecond)
		app.checkTimers()
		app.checkTimers()
		if len(*started) != 1 || (*started)[0].argv[1] != "--settings" {
			t.Fatalf("Shift %v: %d starts after the hold, want 1", shift, len(*started))
		}
		app.handleAction(Action{Type: ActionPress}, app.kb, nil, app.out())
		if *cycles != 0 {
			t.Errorf("Shift %v: the release after the hold changed the theme", shift)
		}
		if app.kb.SkipPress {
			t.Errorf("Shift %v: the release did not use up the skip", shift)
		}
	}
	app, now, started, cycles := themeHoldApp(t, 500)
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(200 * time.Millisecond)
	app.checkTimers()
	app.handleAction(Action{Type: ActionPress}, app.kb, nil, app.out())
	*now = now.Add(time.Second)
	app.checkTimers()
	if len(*started) != 0 {
		t.Error("a tap opened the settings window")
	}
	if *cycles != 1 {
		t.Errorf("a tap changed the theme %d times, want 1", *cycles)
	}
}

// Let go before the hold ends: a tap up to 499 ms, as on the close button; later it changes
// nothing. The next tap counts again.
func TestThemeHoldLetGoEarly(t *testing.T) {
	for _, tc := range []struct{ ms, want int }{{499, 1}, {500, 0}, {1999, 0}} {
		app, now, started, cycles := themeHoldApp(t, 2000)
		press := func(ms int) {
			app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
			*now = now.Add(time.Duration(ms) * time.Millisecond)
			app.checkTimers()
			app.handleAction(Action{Type: ActionPress}, app.kb, nil, app.out())
		}
		press(tc.ms)
		if *cycles != tc.want || len(*started) != 0 {
			t.Errorf("%d ms: %d theme changes and %d starts, want %d and 0", tc.ms, *cycles, len(*started), tc.want)
		}
		if app.kb.LongPressActive || app.kb.HoldFill() != 0 {
			t.Errorf("%d ms: the hold still runs after the release", tc.ms)
		}
		press(100)
		if *cycles != tc.want+1 {
			t.Errorf("a tap after %d ms: %d theme changes, want %d", tc.ms, *cycles, tc.want+1)
		}
	}
}

// Off the Theme key before the hold ends: nothing opens
func TestThemeHoldMovedOff(t *testing.T) {
	app, now, started, _ := themeHoldApp(t, 500)
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	app.kb.Navigate(-1, 0)
	*now = now.Add(time.Second)
	app.checkTimers()
	if len(*started) != 0 {
		t.Error("moving off Theme still opened the settings window")
	}
}

// A failed start, or no binary to start, says so and does not try again
func TestThemeHoldStartFails(t *testing.T) {
	app, now, started, _ := themeHoldApp(t, 500)
	app.startSettings = func(l settingsLaunch) error { *started = append(*started, l); return errors.New("no setsid") }
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(time.Second)
	app.checkTimers()
	app.checkTimers()
	if len(*started) != 1 {
		t.Errorf("%d tries after a failure, want 1", len(*started))
	}
	if app.rend.flashText != "Settings Unavailable" {
		t.Errorf("flash %q after a failed start, want Settings Unavailable", app.rend.flashText)
	}
	app, now, started, _ = themeHoldApp(t, 500)
	app.settings = nil
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(time.Second)
	app.checkTimers()
	if len(*started) != 0 || app.rend.flashText != "Settings Unavailable" {
		t.Errorf("no binary: %d starts, flash %q", len(*started), app.rend.flashText)
	}
}

// Theme's hint: the Shift action, then its hold with a clock
func TestThemeHint(t *testing.T) {
	kb, _ := holdKeyboard(t)
	cursorOn(t, kb, themeKeyLabel)
	h := kb.KeyHint()
	if len(h) != 2 || h[0].Label != "Previous Theme" || !h[0].Shift || h[1].Label != "Settings" || !h[1].Clock || h[1].Shift {
		t.Fatalf("Theme hint %+v, want Shift+Previous Theme, then a clock and Settings", h)
	}
}

// A hold uses up armed modifiers as a tap does: Shift tapped on (not held),
// Ctrl armed, then a hold on Theme, and the next key gets neither
func TestThemeHoldUsesUpArmed(t *testing.T) {
	app, now, _, _ := themeHoldApp(t, 500)
	app.kb.ShiftActive, app.kb.CtrlActive = true, true
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(time.Second)
	app.checkTimers()
	if app.kb.ShiftActive || app.kb.CtrlActive {
		t.Errorf("after the hold: Shift %v, Ctrl %v, want both used up", app.kb.ShiftActive, app.kb.CtrlActive)
	}
	app, now, _, _ = themeHoldApp(t, 500)
	app.kb.ShiftActive, app.kb.ShiftHeld = true, true
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(time.Second)
	app.checkTimers()
	if !app.kb.ShiftActive {
		t.Error("Shift held on the trigger was let go by the hold")
	}
}

// Theme's clock fills by mode_hold_ms, not long_press_ms (200 here: too short to fill)
func TestThemeHoldClockFillsByModeHold(t *testing.T) {
	app, now, _, _ := themeHoldApp(t, 2000)
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(500 * time.Millisecond)
	app.checkTimers()
	if app.kb.HoldStep != holdSteps/4 || app.kb.HoldFill() != holdSteps/4 {
		t.Errorf("Theme at 500 ms of 2000: step %d fill %d, want %d", app.kb.HoldStep, app.kb.HoldFill(), holdSteps/4)
	}
}

// The release read before the timer in the pass the hold ran out: the window
// opens all the same, once, and the theme stays
func TestThemeHoldReleaseReadLate(t *testing.T) {
	app, now, started, cycles := themeHoldApp(t, 2000)
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(2 * time.Second)
	app.handleAction(Action{Type: ActionPress}, app.kb, nil, app.out())
	app.checkTimers()
	if len(*started) != 1 || *cycles != 0 || app.kb.SkipPress {
		t.Errorf("%d starts, %d theme changes, skip %v; want 1, 0, false", len(*started), *cycles, app.kb.SkipPress)
	}
}

// Only Theme's hold is dropped when let go midway: with a longer long_press_ms
// a slow tap on Super still arms it
func TestSlowTapStillTaps(t *testing.T) {
	app, now, _, _ := themeHoldApp(t, 2000)
	app.config.Gamepad.LongPressMs = 2000
	cursorOn(t, app.kb, "Super")
	app.handleAction(Action{Type: ActionPressStart}, app.kb, nil, app.out())
	*now = now.Add(1200 * time.Millisecond)
	app.checkTimers()
	app.handleAction(Action{Type: ActionPress}, app.kb, nil, app.out())
	if !app.kb.MetaActive {
		t.Error("Super let go after 1.2 s of 2 did not arm")
	}
}
