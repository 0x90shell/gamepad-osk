package main

import (
	"slices"
	"testing"
	"time"
)

func actionTypes(as []Action) []ActionType {
	var out []ActionType
	for _, a := range as {
		out = append(out, a.Type)
	}
	return out
}

// closeDown and closeUp are the close button's press and release
func (l *testLoop) closeDown() {
	l.app.handleAction(Action{Type: ActionCloseDown}, l.app.kb, l.app.inj, l.app.out())
}

func (l *testLoop) closeUp() {
	l.app.handleAction(Action{Type: ActionCloseUp}, l.app.kb, l.app.inj, l.app.out())
}

// The three zones from the press: a tap closes, a release after the hint
// does nothing, a full hold switches the mode. In both daemon and plain mode.
func TestModeHoldZones(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		for _, tc := range []struct {
			ms               int
			closes, switches bool
		}{
			{0, true, false}, {holdHintMs - 1, true, false},
			{holdHintMs, false, false}, {1999, false, false},
			{2000, false, true},
		} {
			l := newTestLoop(t)
			app := l.app
			app.daemon = daemon
			l.closeDown()
			for step := 0; step < tc.ms; step += 100 {
				l.advance(min(100, tc.ms-step))
				app.checkTimers()
			}
			l.closeUp()
			closed := !app.running.Load()
			if daemon {
				closed = app.togglePending
			}
			if closed != tc.closes || app.kb.MouseMode != tc.switches {
				t.Errorf("daemon %v, release at %d ms: closed %v, mouse mode %v; want %v, %v",
					daemon, tc.ms, closed, app.kb.MouseMode, tc.closes, tc.switches)
			}
			if app.kb.ModeHold || !app.closeAt.IsZero() {
				t.Errorf("daemon %v, release at %d ms: hold left on (hint %v)", daemon, tc.ms, app.kb.ModeHold)
			}
		}
	}
}

const holdHintMs, modeHintMs = int(holdHintAfter / time.Millisecond), int(modeHintAfter / time.Millisecond)

// The hint shows from modeHintAfter with the close button's chip and a
// filling clock; it names the mode the hold leads to
func TestModeHoldHint(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	kb.CloseHint = []HintItem{{Text: "B"}}
	l.closeDown()
	l.advance(modeHintMs - 1)
	app.checkTimers()
	if modeHintMs < 100 || modeHintMs > 200 {
		t.Errorf("the hint shows after %d ms, want after a quick tap and at once", modeHintMs)
	}
	if kb.ModeHold || kb.KeyHint() != nil && kb.KeyHint()[0].Text == "B" {
		t.Fatal("hint shown before modeHintAfter")
	}
	l.advance(1)
	app.rend.dirtyFrames = 0
	app.checkTimers()
	h := kb.KeyHint()
	if !kb.ModeHold || len(h) != 1 || h[0].Text != "B" || !h[0].Clock || h[0].Label != "Mouse Mode" || h[0].Fill != modeHintMs*holdSteps/2000 {
		t.Fatalf("at the hint: hold %v, hint %+v; want B, a clock just started, Mouse Mode", kb.ModeHold, h)
	}
	if app.rend.dirtyFrames == 0 {
		t.Error("the hint's start drew no frame")
	}
	l.advance(1000 - modeHintMs) // half the hold
	app.rend.dirtyFrames = 0
	app.checkTimers()
	if h := kb.KeyHint(); h[0].Fill != holdSteps/2 || app.rend.dirtyFrames == 0 {
		t.Errorf("at 1000 ms: clock %d, %d frames; want %d and a new frame", h[0].Fill, app.rend.dirtyFrames, holdSteps/2)
	}
	l.advance(999)
	app.checkTimers()
	if kb.ModeFill != holdSteps-1 {
		t.Errorf("fill at 1999 ms = %d, want %d", kb.ModeFill, holdSteps-1)
	}
	l.advance(1)
	app.checkTimers()
	if !kb.MouseMode || kb.ModeHold || app.rend.flashText != "Mouse Mode" {
		t.Fatalf("after the hold: mouse %v, hint %v, flash %q", kb.MouseMode, kb.ModeHold, app.rend.flashText)
	}
	l.closeUp()
	l.closeDown()
	l.advance(modeHintMs)
	app.checkTimers()
	if h := kb.KeyHint(); len(h) != 1 || h[0].Label != "Keyboard" {
		t.Errorf("hint in mouse mode = %+v, want Keyboard", h)
	}
	l.advance(2000 - modeHintMs)
	app.checkTimers()
	if kb.MouseMode || app.rend.flashText != "Keyboard" {
		t.Errorf("second hold: mouse %v, flash %q; want the keyboard back", kb.MouseMode, app.rend.flashText)
	}
	if !app.running.Load() {
		t.Error("a hold quit the app")
	}
}

// In mouse mode a tap goes back to the keyboard and the next one closes, also with a press that
// can't be held. In both daemon and plain mode.
func TestMouseModeTapGoesBack(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		for _, tapOnly := range []bool{false, true} {
			l := newTestLoop(t)
			app := l.app
			app.daemon = daemon
			app.setMouseMode(true)
			tap := func() {
				app.handleAction(Action{Type: ActionCloseDown, NoHold: tapOnly}, app.kb, app.inj, app.out())
				l.advance(holdHintMs - 1)
				app.checkTimers()
				l.closeUp()
			}
			tap()
			if app.kb.MouseMode || !app.running.Load() || app.togglePending || app.rend.flashText != "Keyboard" {
				t.Errorf("daemon %v, tap only %v: mouse mode %v, running %v, hide %v, message %q; want the keyboard",
					daemon, tapOnly, app.kb.MouseMode, app.running.Load(), app.togglePending, app.rend.flashText)
			}
			tap()
			if app.running.Load() != daemon || app.togglePending != daemon {
				t.Errorf("daemon %v, tap only %v: the second tap did not close", daemon, tapOnly)
			}
		}
	}
}

// A hold right after a message takes the message down, so its hint and clock show from the start
func TestHoldEndsMessage(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.setMouseMode(true)
	l.closeDown()
	l.advance(modeHintMs - 1)
	app.checkTimers()
	if app.rend.flashText != "Mouse Mode" {
		t.Errorf("before the hint: message %q, want it left", app.rend.flashText)
	}
	l.advance(1)
	app.checkTimers()
	if app.rend.flashing() || !app.kb.ModeHold {
		t.Errorf("at the hint: message %q, hint %v", app.rend.flashText, app.kb.ModeHold)
	}
	app.out().Flash("Saved") // a message during the hold is new: it stays
	l.advance(100)
	app.checkTimers()
	if app.rend.flashText != "Saved" {
		t.Error("the hold took down a later message")
	}

	l = newTestLoop(t)
	app, now := l.app, l.app.clock
	app.kb.now = now
	cursorOn(t, app.kb, themeKeyLabel)
	app.out().Flash("Theme")
	app.kb.StartLongPress()
	l.advance(1000)
	app.checkTimers()
	if app.rend.flashing() {
		t.Error("the Theme key's hold left the message over its clock")
	}
}

// The hold is mode_hold_ms
func TestModeHoldTakesModeHoldMs(t *testing.T) {
	l := newTestLoop(t)
	l.app.config.Gamepad.ModeHoldMs = 3000
	l.closeDown()
	l.advance(2999)
	l.app.checkTimers()
	if l.app.kb.MouseMode {
		t.Fatal("switched before mode_hold_ms")
	}
	l.advance(1)
	l.app.checkTimers()
	if !l.app.kb.MouseMode {
		t.Error("no switch at mode_hold_ms")
	}
}

// A cancel, a release with no press and the popup: no tap, no switch
func TestModeHoldNoTap(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(l *testLoop)
	}{
		{"cancelled", func(l *testLoop) {
			l.closeDown()
			l.app.handleAction(Action{Type: ActionCloseCancel}, l.app.kb, l.app.inj, l.app.out())
		}},
		{"no press seen", func(_ *testLoop) {}},
		{"popup open", func(l *testLoop) {
			l.app.kb.AccentPopup = &AccentPopupState{Accents: accentE}
			l.closeDown()
			if l.app.kb.AccentPopup != nil {
				l.tst.Error("popup open: the press did not back out of it")
			}
		}},
	} {
		l := newTestLoop(t)
		tc.do(l)
		for range 25 {
			l.advance(100)
			l.app.checkTimers()
		}
		l.closeUp()
		if !l.app.running.Load() || l.app.kb.MouseMode {
			t.Errorf("%s: running %v, mouse mode %v; want running, keyboard", tc.name, l.app.running.Load(), l.app.kb.MouseMode)
		}
		// a tap after it still closes
		l.closeDown()
		l.closeUp()
		if l.app.running.Load() {
			t.Errorf("%s: the next tap did not close", tc.name)
		}
	}
}

// The switch lets go of held keys, modifiers and repeats
func TestModeSwitchReleasesHeld(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	app.handleAction(Action{Type: ActionShiftOn}, kb, app.inj, app.rend)
	app.startRepeat(ActionBackspace)
	_ = l.keys()
	l.closeDown()
	l.advance(2000)
	app.checkTimers()
	if !kb.MouseMode || kb.ShiftHeld || kb.ShiftActive || app.repeatAction != ActionNone {
		t.Errorf("mouse %v, shift held %v on %v, repeat %v", kb.MouseMode, kb.ShiftHeld, kb.ShiftActive, app.repeatAction)
	}
	if !slices.Contains(l.keys(), keyEvent{KEY_LEFTSHIFT, 0}) {
		t.Error("Shift not released at the switch")
	}
}

// Every way out ends mouse mode and a hold in progress; the next show opens
// the keyboard
func TestMouseModeResets(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(l *testLoop)
	}{
		{"hide", func(l *testLoop) { l.app.togglePending = true; l.app.applyToggle() }},
		{"IPC hold", func(l *testLoop) {
			l.app.holds = 1
			l.app.holdWait = []chan struct{}{make(chan struct{})}
			l.app.applyToggle()
		}},
		{"pad loss", func(l *testLoop) { l.pad.loseOnRead = true; l.app.pollPad() }},
	} {
		l := newTestLoop(t)
		app, kb := l.app, l.app.kb
		kb.MouseMode = true
		l.closeDown()
		l.advance(holdHintMs)
		app.checkTimers()
		tc.do(l)
		if kb.MouseMode || kb.ModeHold || !app.closeAt.IsZero() {
			t.Errorf("%s: mouse %v, hint %v, timing %v", tc.name, kb.MouseMode, kb.ModeHold, !app.closeAt.IsZero())
		}
		if !app.visible {
			app.holds = 0
			app.togglePending = true
			app.applyToggle()
		}
		l.advance(2000)
		app.checkTimers()
		l.closeUp() // the late release of the held button
		if kb.MouseMode || !app.running.Load() {
			t.Errorf("%s: after the reset and the late release: mouse %v, running %v", tc.name, kb.MouseMode, app.running.Load())
		}
	}
}

// A show clears mouse mode whatever set it; a settings window that had the
// pad ends a hold
func TestShowOpensKeyboard(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.visible = false
	app.kb.MouseMode = true
	app.togglePending = true
	app.applyToggle()
	if !app.visible || app.kb.MouseMode {
		t.Errorf("show: visible %v, mouse mode %v", app.visible, app.kb.MouseMode)
	}
	app.kb.MouseMode = true
	l.closeDown()
	app.syncPending = true
	app.applyToggle()
	l.advance(2000)
	app.checkTimers()
	if app.kb.MouseMode || !app.closeAt.IsZero() {
		t.Errorf("after the settings window's grab: mouse mode %v, timing %v", app.kb.MouseMode, !app.closeAt.IsZero())
	}
}

// A hidden keyboard starts no hold
func TestNoModeHoldWhileHidden(t *testing.T) {
	l := newTestLoop(t)
	l.app.visible = false
	l.closeDown()
	if !l.app.closeAt.IsZero() {
		t.Error("hold started while hidden")
	}
}

// The input side wakes for the hint, each clock step and the switch
func TestIdleWaitModeHold(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	l.closeDown()
	if got := app.idleWait(); got != modeHintAfter {
		t.Errorf("wait at the press = %v, want %v", got, modeHintAfter)
	}
	l.advance(holdHintMs)
	app.checkTimers() // 500 ms: fill 10 of 40
	if got := app.idleWait(); got != 50*time.Millisecond {
		t.Errorf("wait at 500 ms = %v, want 50ms (the next step of 2 s)", got)
	}
	l.advance(1950 - holdHintMs)
	app.checkTimers() // fill 39
	if got := app.idleWait(); got != 50*time.Millisecond {
		t.Errorf("wait at the last step = %v, want 50ms (the switch)", got)
	}
	app.endModeHold()
	if got := app.idleWait(); got != maxIdleWait {
		t.Errorf("wait with no hold = %v, want %v", got, maxIdleWait)
	}
}

// The reader: another button or trigger down during the hold cancels it,
// once; stick moves never do
func TestCloseHoldCancel(t *testing.T) {
	press := func(gp *GamepadReader, code uint16, v int32) []ActionType {
		return actionTypes(gp.feed(evdevEV_KEY, code, v))
	}
	axis := func(gp *GamepadReader, code uint16, v int32) []ActionType {
		return actionTypes(gp.feed(evdevEV_ABS, code, v))
	}
	gp := newTestGamepad()
	if got := press(gp, BTN_EAST, 1); !slices.Equal(got, []ActionType{ActionCloseDown}) {
		t.Fatalf("B press = %v", got)
	}
	if got := press(gp, BTN_SOUTH, 1); !slices.Equal(got, []ActionType{ActionPressStart, ActionCloseCancel}) {
		t.Errorf("A during the hold = %v, want press start then cancel", got)
	}
	if got := press(gp, BTN_WEST, 1); slices.Contains(got, ActionCloseCancel) {
		t.Errorf("second button sent a second cancel: %v", got)
	}
	press(gp, BTN_SOUTH, 0)
	press(gp, BTN_WEST, 0)
	if got := press(gp, BTN_EAST, 0); !slices.Equal(got, []ActionType{ActionCloseUp}) {
		t.Errorf("B release = %v", got)
	}

	// no hold: no cancel
	if got := press(gp, BTN_SOUTH, 1); slices.Contains(got, ActionCloseCancel) {
		t.Errorf("A with B up sent a cancel: %v", got)
	}
	// B pressed while A is down: a tap only, no hold
	if got := gp.feed(evdevEV_KEY, BTN_EAST, 1); len(got) != 1 || got[0].Type != ActionCloseDown || !got[0].NoHold {
		t.Errorf("B with A down = %+v, want one close down marked no hold", got)
	}
	press(gp, BTN_SOUTH, 0)
	press(gp, BTN_EAST, 0)
	// a new hold can be cancelled again
	if got := gp.feed(evdevEV_KEY, BTN_EAST, 1); len(got) != 1 || got[0].NoHold {
		t.Errorf("B alone = %+v, want a hold", got)
	}
	if got := press(gp, BTN_SOUTH, 1); !slices.Contains(got, ActionCloseCancel) {
		t.Errorf("A during the second hold = %v, want a cancel", got)
	}

	for _, tc := range []struct {
		name   string
		code   uint16
		v      int32
		cancel bool
	}{
		{"d-pad hat", ABS_HAT0X, 1, true},
		{"d-pad hat up", ABS_HAT0Y, -1, true},
		{"right trigger", ABS_RZ, 200, true},
		{"trigger at rest", ABS_RZ, 10, false},
		{"nav stick", ABS_X, 30000, false},
		{"mouse stick", ABS_RX, 30000, false},
	} {
		gp := newTestGamepad()
		press(gp, BTN_EAST, 1)
		if got := axis(gp, tc.code, tc.v); slices.Contains(got, ActionCloseCancel) != tc.cancel {
			t.Errorf("%s during the hold: %v, cancel want %v", tc.name, got, tc.cancel)
		}
	}
}

// A toggle combo with B cancels the hold, B first or second; B's release is swallowed
func TestCloseHoldCombo(t *testing.T) {
	for _, bFirst := range []bool{true, false} {
		cfg := DefaultConfig()
		cfg.Gamepad.ToggleCombo = "b+start"
		gp := NewGamepadReader(cfg)
		gp.initButtonMap()
		var got []ActionType
		order := []uint16{BTN_EAST, 0x13b}
		if !bFirst {
			order = []uint16{0x13b, BTN_EAST}
		}
		for _, c := range order {
			got = append(got, actionTypes(gp.feed(evdevEV_KEY, c, 1))...)
		}
		if !slices.Contains(got, ActionToggle) {
			t.Fatalf("B first %v: combo did not fire: %v", bFirst, got)
		}
		if bFirst && !slices.Contains(got, ActionCloseCancel) {
			t.Errorf("B first: hold not cancelled: %v", got)
		}
		if !bFirst && slices.Contains(got, ActionCloseDown) {
			t.Errorf("B second: a hold started: %v", got)
		}
		if up := actionTypes(gp.feed(evdevEV_KEY, BTN_EAST, 0)); len(up) != 0 {
			t.Errorf("B first %v: release after the combo = %v, want nothing", bFirst, up)
		}
	}
}

// Close on a trigger: down and up on its edges, and it does not cancel itself
func TestCloseHoldOnTrigger(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.Buttons.Close, cfg.Gamepad.Buttons.Enter = "rt", "b"
	gp := NewGamepadReader(cfg)
	gp.initButtonMap()
	if got := actionTypes(gp.feed(evdevEV_ABS, ABS_RZ, 200)); !slices.Equal(got, []ActionType{ActionCloseDown}) {
		t.Errorf("RT pull = %v, want close down alone", got)
	}
	if got := actionTypes(gp.feed(evdevEV_ABS, ABS_RZ, 220)); len(got) != 0 {
		t.Errorf("RT moving while held = %v, want nothing", got)
	}
	if got := actionTypes(gp.feed(evdevEV_ABS, ABS_RZ, 0)); !slices.Equal(got, []ActionType{ActionCloseUp}) {
		t.Errorf("RT let go = %v, want close up", got)
	}
}

// The mode hold's hint shows the close button's chip, wherever close is
func TestPadMarksCloseChip(t *testing.T) {
	for _, btn := range []string{"b", "a"} {
		cfg := DefaultConfig()
		cfg.Gamepad.Buttons.Close, cfg.Gamepad.Buttons.Press = btn, map[string]string{"b": "a", "a": "b"}[btn]
		kb := NewKeyboardState(LayoutQWERTY)
		padMarks(kb, cfg, GetControllerProfile("xbox"), bothSticks, false)
		want := buttonChip(cfg.Gamepad, btn, cfg.Theme.KeyHints, GetControllerProfile("xbox"))
		if len(kb.CloseHint) != 1 || len(want) != 1 || kb.CloseHint[0] != want[0] {
			t.Errorf("close %s: chip %+v, want %+v", btn, kb.CloseHint, want)
		}
		if kb.CloseHint[0] == kb.SuperHint[0] {
			t.Errorf("close %s: the close chip is the press chip", btn)
		}
	}
}

// A release read in the same pass the hold ran out, before the timers, still switches
func TestModeHoldReleaseAtDeadline(t *testing.T) {
	l := newTestLoop(t)
	l.closeDown()
	l.advance(2000)
	l.closeUp()
	if !l.app.kb.MouseMode || !l.app.running.Load() {
		t.Errorf("release at 2000 ms before checkTimers: mouse mode %v, running %v", l.app.kb.MouseMode, l.app.running.Load())
	}
}

// A trigger not read yet is not held, whatever its range: B alone is no cancel
func TestCloseHoldUnreadTrigger(t *testing.T) {
	gp := newTestGamepad()
	gp.axesKnown = true
	gp.hasAxis[ABS_Z], gp.hasAxis[ABS_RZ] = true, true
	gp.axisRanges[ABS_Z], gp.axisRanges[ABS_RZ] = axisRange{-32768, 32767}, axisRange{-32768, 32767}
	if got := gp.feed(evdevEV_KEY, BTN_EAST, 1); len(got) != 1 || got[0].Type != ActionCloseDown || got[0].NoHold {
		t.Errorf("B with unread symmetric triggers = %+v, want a hold", got)
	}
	gp.feed(evdevEV_KEY, BTN_EAST, 0)
	delete(gp.hasAxis, ABS_RZ)
	gp.axisState[ABS_RZ] = 0 // read, but the pad has no such axis
	if got := gp.feed(evdevEV_KEY, BTN_EAST, 1); len(got) != 1 || got[0].Type != ActionCloseDown || got[0].NoHold {
		t.Errorf("B with a missing trigger axis = %+v, want a hold", got)
	}
}

// SyncQuiet fires nothing: no cancel left over for a later event
func TestCloseHoldSyncQuietNoCancel(t *testing.T) {
	gp := newTestGamepad()
	gp.feed(evdevEV_KEY, BTN_EAST, 1)
	var keys [96]byte
	keys[BTN_EAST/8] |= 1 << (BTN_EAST % 8)
	gp.syncQuietFrom(keys[:], map[uint16]int32{ABS_HAT0X: 1})
	if got := gp.feed(evdevEV_KEY, BTN_EAST, 0); len(got) != 0 {
		t.Errorf("B's release after the sync = %v, want nothing (swallowed)", actionTypes(got))
	}
	gp.feed(evdevEV_ABS, ABS_HAT0X, 0)
	if got := actionTypes(gp.feed(evdevEV_KEY, BTN_EAST, 1)); !slices.Equal(got, []ActionType{ActionCloseDown}) {
		t.Errorf("first B after the sync = %v, want close down alone", got)
	}
}

// B pressed with another button down (Shift held, say) still closes on a tap,
// but shows no hint and never switches
func TestModeHoldTapOnly(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.daemon = true
	tapOnly := func() { app.handleAction(Action{Type: ActionCloseDown, NoHold: true}, app.kb, app.inj, app.out()) }
	tapOnly()
	for range 25 {
		l.advance(100)
		app.checkTimers()
	}
	if app.kb.ModeHold || app.kb.MouseMode {
		t.Errorf("tap-only hold: hint %v, mouse mode %v", app.kb.ModeHold, app.kb.MouseMode)
	}
	if got := app.idleWait(); got != maxIdleWait {
		t.Errorf("tap-only hold: wait %v, want %v (nothing to time)", got, maxIdleWait)
	}
	l.closeUp()
	if app.kb.MouseMode || app.togglePending {
		t.Errorf("tap-only release at 2.5 s: mouse mode %v, hidden %v", app.kb.MouseMode, app.togglePending)
	}
	tapOnly()
	l.advance(100)
	l.closeUp()
	if !app.togglePending {
		t.Error("a tap-only tap did not hide")
	}
}

// A trigger or hat already down when B goes down makes it a tap only; a held
// trigger's jitter during the hold is no press and cancels nothing
func TestCloseHoldOtherAxisHeld(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      uint16
		down, wob int32
	}{
		{"shift trigger", ABS_Z, 150, 160},
		{"right trigger", ABS_RZ, 150, 160},
		{"d-pad hat", ABS_HAT0X, -1, -1},
	} {
		gp := newTestGamepad()
		gp.feed(evdevEV_ABS, tc.code, tc.down)
		got := gp.feed(evdevEV_KEY, BTN_EAST, 1)
		if len(got) != 1 || got[0].Type != ActionCloseDown || !got[0].NoHold {
			t.Errorf("%s held, then B = %+v, want one close down marked no hold", tc.name, got)
		}
		if got := actionTypes(gp.feed(evdevEV_ABS, tc.code, tc.wob)); slices.Contains(got, ActionCloseCancel) {
			t.Errorf("%s moving while held cancelled: %v", tc.name, got)
		}
		if got := actionTypes(gp.feed(evdevEV_KEY, BTN_EAST, 0)); !slices.Equal(got, []ActionType{ActionCloseUp}) {
			t.Errorf("%s held: B release = %v, want close up alone", tc.name, got)
		}
	}
	// B alone never counts itself as another button
	gp := newTestGamepad()
	if got := gp.feed(evdevEV_KEY, BTN_EAST, 1); len(got) != 1 || got[0].NoHold {
		t.Errorf("B alone = %+v, want a hold", got)
	}
}

// After dropped events, a close trigger read down with another button held is a tap only too
func TestCloseHoldResyncTapOnly(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.Buttons.Close, cfg.Gamepad.Buttons.Enter = "rt", "b"
	gp := NewGamepadReader(cfg)
	gp.initButtonMap()
	gp.feed(evdevEV_KEY, BTN_SOUTH, 1)
	var keys [96]byte
	keys[BTN_SOUTH/8] |= 1 << (BTN_SOUTH % 8)
	var down []Action
	for _, a := range gp.resyncFrom(keys[:], map[uint16]int32{ABS_RZ: 200}) {
		if a.Type == ActionCloseDown {
			down = append(down, a)
		}
	}
	if len(down) != 1 || !down[0].NoHold {
		t.Errorf("RT read down after the drop, A held: %+v, want one close down marked no hold", down)
	}
}
