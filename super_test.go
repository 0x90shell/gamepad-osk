package main

import (
	"testing"
	"time"
)

// onSuper puts the cursor on the Super key.
func onSuper(t *testing.T, kb *KeyboardState) {
	t.Helper()
	for r, row := range kb.Layout {
		for c, k := range row {
			if k.ModifierType == "meta" {
				kb.CursorRow, kb.CursorCol = r, c
				return
			}
		}
	}
	t.Fatal("no Super key in the layout")
}

// holdSuper presses the press button on Super and lets long_press_ms pass.
func holdSuper(l *testLoop) {
	app := l.app
	app.handleAction(Action{Type: ActionPressStart}, app.kb, app.inj, app.rend)
	app.kb.LongPressStart = time.Now().Add(-time.Duration(app.config.Gamepad.LongPressMs+50) * time.Millisecond)
	app.checkTimers()
}

func release(l *testLoop) {
	l.app.handleAction(Action{Type: ActionPress}, l.app.kb, l.app.inj, l.app.rend)
}

// #11: a hold sends Super down and up on its own, and the release after it does not arm Super.
func TestSuperHoldSendsSuperAlone(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	onSuper(t, kb)
	holdSuper(l)
	got := l.keys()
	want := []keyEvent{{KEY_LEFTMETA, 1}, {KEY_LEFTMETA, 0}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("hold sent %v, want %v", got, want)
	}
	if kb.MetaActive || !kb.IsFlashed(kb.CurrentKey()) {
		t.Errorf("after the hold: armed %v, blinking %v; want not armed, blinking", kb.MetaActive, kb.IsFlashed(kb.CurrentKey()))
	}
	if got := l.app.rend.flashText; got != "Super pressed" {
		t.Errorf("status message %q, want %q", got, "Super pressed")
	}
	release(l)
	if kb.MetaActive {
		t.Error("the release after the hold armed Super")
	}
	if k := l.keys(); len(k) != 0 {
		t.Errorf("the release after the hold sent %v", k)
	}
}

// #11: a tap still arms Super and sends nothing.
func TestSuperTapArms(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	onSuper(t, kb)
	l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
	l.app.checkTimers() // not held long enough
	release(l)
	if !kb.MetaActive {
		t.Error("a tap did not arm Super")
	}
	if k := l.keys(); len(k) != 0 {
		t.Errorf("a tap sent %v", k)
	}
}

// #11: a hold while Super is armed sends it alone and clears the armed state.
func TestSuperHoldWhileArmed(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	onSuper(t, kb)
	kb.MetaActive = true
	holdSuper(l)
	got := l.keys()
	if len(got) != 2 || got[0] != (keyEvent{KEY_LEFTMETA, 1}) || got[1] != (keyEvent{KEY_LEFTMETA, 0}) {
		t.Fatalf("hold while armed sent %v, want Super down and up", got)
	}
	release(l)
	if kb.MetaActive {
		t.Error("Super still armed after a hold")
	}
}

// #11: the hint names the press button, through remaps and swap_ab.
func TestSuperHintFollowsPress(t *testing.T) {
	cfg := DefaultConfig()
	h := BuildSuperHint(cfg.Gamepad, "generic", ControllerProfiles[ProfileGeneric])
	south := padTable(cfg.Gamepad)["a"].Glyph
	if len(h) != 1 || h[0].Badge.Icon != south || h[0].Label != "tap: modifier   hold: press alone" {
		t.Fatalf("hint %+v, want one a glyph %q with tap and hold", h, south)
	}
	cfg.Gamepad.Buttons.Press = "x"
	if h = BuildSuperHint(cfg.Gamepad, "generic", ControllerProfiles[ProfileGeneric]); h[0].Badge.Icon != padTable(cfg.Gamepad)["x"].Glyph || h[0].Badge.Label != "X" {
		t.Errorf("press = x: hint %+v", h)
	}
	cfg = DefaultConfig()
	cfg.Gamepad.SwapAB = "true" // a driver fix: the code moves, the glyph stays with the place
	if h = BuildSuperHint(cfg.Gamepad, "generic", ControllerProfiles[ProfileGeneric]); h[0].Badge.Icon != south {
		t.Errorf("swap_ab: hint glyph %q, want the bottom button's %q", h[0].Badge.Icon, south)
	}
}

// #11: moving off Super mid-hold cancels the hold: no Super, and no popup on the key it moved to.
func TestSuperHoldMovedOffSendsNothing(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	onSuper(t, kb)
	kb.ShiftActive = true // so a popup could open on e if the hold followed the cursor
	l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
	kb.CursorRow, kb.CursorCol = 2, 3
	if len(kb.CurrentKey().Accents) == 0 {
		t.Fatalf("row 2 col 3 is %q, want a vowel with accents", kb.CurrentKey().Label)
	}
	kb.LongPressStart = time.Now().Add(-time.Second)
	l.app.checkTimers()
	if k := l.keys(); len(k) != 0 || kb.AccentPopup != nil || kb.LongPressActive {
		t.Errorf("moved off Super mid-hold: sent %v, popup %v, timer %v; want nothing", k, kb.AccentPopup != nil, kb.LongPressActive)
	}
}

// #11: a hold that starts on a vowel (Shift on) and moves to Super sends nothing.
func TestVowelHoldMovedToSuperSendsNothing(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	kb.ShiftActive = true
	kb.CursorRow, kb.CursorCol = 2, 3
	if len(kb.CurrentKey().Accents) == 0 {
		t.Fatalf("row 2 col 3 is %q, want a vowel with accents", kb.CurrentKey().Label)
	}
	l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
	if !kb.LongPressActive {
		t.Fatal("Shift + press on e did not start the hold")
	}
	onSuper(t, kb)
	kb.LongPressStart = time.Now().Add(-time.Second)
	l.app.checkTimers()
	if k := l.keys(); len(k) != 0 || kb.LoneSuper || kb.AccentPopup != nil {
		t.Errorf("moved from e to Super mid-hold: sent %v, popup %v; want nothing", k, kb.AccentPopup != nil)
	}
}

// #11: released before long_press_ms, the press still arms Super.
func TestSuperShortHoldArms(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	onSuper(t, kb)
	l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
	kb.LongPressStart = time.Now().Add(-time.Duration(l.app.config.Gamepad.LongPressMs-100) * time.Millisecond)
	l.app.checkTimers()
	release(l)
	if !kb.MetaActive {
		t.Error("a hold shorter than long_press_ms did not arm Super")
	}
	if k := l.keys(); len(k) != 0 {
		t.Errorf("a short hold sent %v", k)
	}
}

// #11: a hold on a key that is neither Super nor a vowel with Shift starts nothing.
func TestOtherModifierHoldStartsNothing(t *testing.T) {
	l := newTestLoop(t)
	kb := l.app.kb
	onSuper(t, kb)
	kb.CursorCol-- // Ctrl, left of Super
	if kb.CurrentKey().ModifierType != "ctrl" {
		t.Fatalf("left of Super is %q, want ctrl", kb.CurrentKey().Label)
	}
	l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
	if kb.LongPressActive {
		t.Error("a press on Ctrl started the hold timer")
	}
	holdSuper(l)
	if k := l.keys(); len(k) != 0 || kb.LoneSuper {
		t.Errorf("a hold on Ctrl sent %v (lone Super %v)", k, kb.LoneSuper)
	}
}
