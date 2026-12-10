package main

import (
	"strings"
	"testing"
	"time"
)

// holdKeyboard is a keyboard on a fake clock, with the press button's chip
func holdKeyboard(t *testing.T) (*KeyboardState, *time.Time) {
	t.Helper()
	kb := NewKeyboardState(LayoutQWERTY)
	now := time.Unix(1000, 0)
	kb.now = func() time.Time { return now }
	padMarks(kb, DefaultConfig(), ControllerProfiles[ProfileXbox], padSticks{}, false)
	if len(kb.SuperHint) == 0 {
		t.Fatal("no press chip for the hints")
	}
	return kb, &now
}

// Super always has a hold; a vowel only while Shift is on; Theme not yet
func TestHasHold(t *testing.T) {
	kb, _ := holdKeyboard(t)
	for _, tc := range []struct {
		label string
		shift bool
		want  bool
	}{
		{"Super", false, true}, {"Super", true, true},
		{"e", true, true}, {"e", false, false}, {"a", true, true},
		{"q", true, false}, {themeKeyLabel, false, false}, {"Shift", true, false},
	} {
		kb.ShiftActive = tc.shift
		cursorOn(t, kb, tc.label)
		if got := kb.HasHold(kb.CurrentKey()); got != tc.want {
			t.Errorf("%s, Shift %v: hold %v, want %v", tc.label, tc.shift, got, tc.want)
		}
	}
}

func hintLabel(kb *KeyboardState) string {
	h := kb.HoldHint()
	if h == nil {
		return "<none>"
	}
	return h[0].Label
}

func TestHoldHint(t *testing.T) {
	kb, _ := holdKeyboard(t)
	cursorOn(t, kb, "Super")
	if got := hintLabel(kb); got != "Tap: Modifier   Hold: Press Alone" {
		t.Errorf("Super: %q", got)
	}
	if kb.HoldHint()[0].Badge != kb.SuperHint[0].Badge {
		t.Error("the hint's chip is not the press button's")
	}
	kb.MetaActive = true
	if got := hintLabel(kb); got != "<none>" {
		t.Errorf("Super armed: %q, want none", got)
	}
	kb.MetaActive = false
	cursorOn(t, kb, "e")
	if got := hintLabel(kb); got != "<none>" {
		t.Errorf("e without Shift: %q, want none", got)
	}
	kb.ShiftActive = true
	if got := hintLabel(kb); got != "Tap: E   Hold: Accents" {
		t.Errorf("e with Shift: %q", got)
	}
	kb.AccentPopup = &AccentPopupState{Accents: accentA}
	if got := hintLabel(kb); got != "<none>" {
		t.Errorf("popup open: %q, want none", got)
	}
	kb.AccentPopup = nil
	cursorOn(t, kb, "q")
	if got := hintLabel(kb); got != "<none>" {
		t.Errorf("q: %q, want none", got)
	}
	kb.SuperHint = nil
	cursorOn(t, kb, "Super")
	if got := hintLabel(kb); got != "<none>" {
		t.Errorf("no press chip: %q, want none", got)
	}
}

// The hint turns to "Keep Holding" once, after max(150 ms, long_press_ms / 3);
// a tap that ends before never shows it
func TestHoldHintDelay(t *testing.T) {
	for _, tc := range []struct {
		ms   int
		want time.Duration
	}{{500, 500 * time.Millisecond / 3}, {200, 150 * time.Millisecond}, {450, 150 * time.Millisecond}, {2000, 2000 * time.Millisecond / 3}} {
		if got := holdHintDelay(tc.ms); got != tc.want {
			t.Errorf("long_press_ms %d: delay %v, want %v", tc.ms, got, tc.want)
		}
		if holdHintDelay(tc.ms) >= time.Duration(tc.ms)*time.Millisecond {
			t.Errorf("long_press_ms %d: the hint would come after the hold fires", tc.ms)
		}
	}
	for _, label := range []string{"Super", "e"} {
		kb, now := holdKeyboard(t)
		kb.ShiftActive = true
		cursorOn(t, kb, label)
		start := *now
		kb.StartLongPress()
		*now = start.Add(holdHintDelay(500) - time.Millisecond)
		if kb.HoldHintDue(500) || kb.HoldHinted {
			t.Errorf("%s: hint changed 1 ms early", label)
		}
		*now = start.Add(holdHintDelay(500))
		if !kb.HoldHintDue(500) {
			t.Errorf("%s: hint not changed at the delay", label)
		}
		if kb.HoldHintDue(500) {
			t.Errorf("%s: hint changed twice for one hold", label)
		}
		if got := hintLabel(kb); !strings.HasPrefix(got, "Keep Holding:") {
			t.Errorf("%s held: %q", label, got)
		}
		kb.CancelLongPress()
		if got := hintLabel(kb); !strings.HasPrefix(got, "Tap:") {
			t.Errorf("%s released: %q, want the tap hint back", label, got)
		}
		// A tap: released before the delay, the hint never changes
		kb.StartLongPress()
		*now = now.Add(100 * time.Millisecond)
		if kb.HoldHintDue(500) {
			t.Errorf("%s: hint changed 100 ms into a tap", label)
		}
		kb.CancelLongPress()
		*now = now.Add(time.Second)
		if kb.HoldHintDue(500) || kb.HoldHinted {
			t.Errorf("%s: hint changed after the tap ended", label)
		}
	}
}

// Moving off the key ends the hold: no "Keep Holding" on another key
func TestHoldHintCursorMoved(t *testing.T) {
	kb, now := holdKeyboard(t)
	cursorOn(t, kb, "Super")
	kb.StartLongPress()
	cursorOn(t, kb, "q")
	*now = now.Add(time.Second)
	if kb.HoldHintDue(500) || kb.HoldHinted {
		t.Error("hint changed with the cursor off the held key")
	}
	if kb.CheckLongPress(500) || kb.LongPressActive || kb.HoldHinted {
		t.Error("hold still on after the cursor moved")
	}
	// Hinted, then onto another key with a hold: its own tap hint, before
	// and after the hold is checked
	kb.ShiftActive = true
	cursorOn(t, kb, "Super")
	kb.StartLongPress()
	*now = now.Add(time.Second)
	if !kb.HoldHintDue(500) {
		t.Fatal("no hint change on Super")
	}
	cursorOn(t, kb, "e")
	if got := hintLabel(kb); got != "Tap: E   Hold: Accents" {
		t.Errorf("moved to e mid-hold: %q", got)
	}
	kb.CheckLongPress(500)
	if kb.LongPressActive || kb.HoldHinted || kb.AccentPopup != nil {
		t.Error("hold still on after the cursor moved to e")
	}
}

// Shift let go during a hold on a vowel: the fold is gone, so the hold
// ends and the popup does not open
func TestHoldEndsWithShift(t *testing.T) {
	kb, now := holdKeyboard(t)
	kb.ShiftActive = true
	cursorOn(t, kb, "e")
	kb.StartLongPress()
	*now = now.Add(time.Second)
	kb.HoldHintDue(500)
	kb.ShiftActive = false
	if kb.CheckLongPress(500) || kb.AccentPopup != nil || kb.LongPressActive || kb.HoldHinted {
		t.Errorf("Shift let go mid-hold: popup %v, hold %v", kb.AccentPopup, kb.LongPressActive)
	}
}

// Shift and Caps: the tap types a lower-case letter, and the hint says so
func TestHoldHintShiftCaps(t *testing.T) {
	kb, _ := holdKeyboard(t)
	kb.ShiftActive, kb.CapsActive = true, true
	cursorOn(t, kb, "e")
	if got := hintLabel(kb); got != "Tap: "+kb.DisplayLabel(kb.CurrentKey())+"   Hold: Accents" || got != "Tap: e   Hold: Accents" {
		t.Errorf("Shift and Caps on e: %q", got)
	}
}

// The fold is drawn in the key's label colour: as readable as the label on
// every key state, in every theme
func TestFoldReadable(t *testing.T) {
	for name, th := range Themes {
		kb := NewKeyboardState(LayoutQWERTY)
		cursorText := readableText(c(255, 255, 255), th.HighlightBg)
		for _, label := range []string{"Super", "e"} {
			cursorOn(t, kb, label)
			key := kb.CurrentKey()
			for _, st := range []struct{ shift, meta, cur bool }{{true, false, false}, {true, false, true}, {false, true, false}, {false, true, true}} {
				kb.ShiftActive, kb.MetaActive = st.shift, st.meta
				if !kb.HasHold(key) {
					continue
				}
				bg, _, text := keyColors(th, cursorText, key, kb, st.cur, false)
				if r := contrastRatio(text, bg); r < 3 {
					t.Errorf("%s, %s %+v: fold %v on %v, contrast %.2f", name, label, st, text, bg, r)
				}
			}
		}
	}
}

func TestFoldInset(t *testing.T) {
	for _, tc := range []struct {
		h     int32
		round bool
		want  float32
	}{{48, false, 2}, {72, false, 3}, {48, true, 2 + keyRadius(48)*0.3}} {
		if got := foldInset(tc.h, tc.round); got != tc.want {
			t.Errorf("key %d round %v: inset %v, want %v", tc.h, tc.round, got, tc.want)
		}
	}
	// on rounded keys the fold's corner is inside the arc
	for _, h := range []int32{24, 48, 96} {
		if foldInset(h, true) < keyRadius(h)*0.293 {
			t.Errorf("key %d: fold outside the rounded corner", h)
		}
	}
}

// A new hold starts with the tap hint, also after a popup or a Super hold
func TestHoldHintResets(t *testing.T) {
	kb, now := holdKeyboard(t)
	kb.ShiftActive = true
	cursorOn(t, kb, "e")
	kb.StartLongPress()
	*now = now.Add(time.Second)
	kb.HoldHintDue(500)
	if !kb.CheckLongPress(500) || kb.AccentPopup == nil {
		t.Fatal("no popup")
	}
	kb.CloseAccentPopup()
	if kb.HoldHinted {
		t.Error("HoldHinted kept after the popup closed")
	}
	cursorOn(t, kb, "Super")
	kb.StartLongPress()
	if kb.HoldHinted || !strings.HasPrefix(hintLabel(kb), "Tap:") {
		t.Errorf("new hold: %q", hintLabel(kb))
	}
	// A Super hold that fired, then a second hold: the tap hint again
	*now = now.Add(time.Second)
	kb.HoldHintDue(500)
	if !kb.CheckLongPress(500) || !kb.LoneSuper {
		t.Fatal("Super hold did not fire")
	}
	if got := hintLabel(kb); !strings.HasPrefix(got, "Tap:") {
		t.Errorf("Super hold fired: %q, want the tap hint", got)
	}
	kb.LoneSuper = false
	kb.StartLongPress()
	if got := hintLabel(kb); !strings.HasPrefix(got, "Tap:") {
		t.Errorf("second Super hold: %q, want the tap hint", got)
	}
}

// The fold takes the top-left corner: no key with a hold has a pad badge
// there, for any controller, hint style or button mapping
func TestHoldKeysHaveNoBadge(t *testing.T) {
	for _, hints := range []string{"pad", "pad_color", "generic", "text", "off"} {
		for id, p := range ControllerProfiles {
			for _, swap := range []bool{false, true} {
				cfg := DefaultConfig()
				cfg.Theme.KeyHints = hints
				if swap {
					cfg.Gamepad.Buttons.Press, cfg.Gamepad.Buttons.Close = "b", "a"
				}
				kb := NewKeyboardState(LayoutQWERTY)
				padMarks(kb, cfg, p, padSticks{}, false)
				kb.ShiftActive = true
				for _, row := range kb.Layout {
					for _, key := range row {
						if _, ok := kb.Badges[key.Code]; ok && kb.HasHold(key) {
							t.Errorf("%s %s swap %v: %s has a hold and a badge", hints, id, swap, key.Label)
						}
					}
				}
			}
		}
	}
}

func TestFoldSize(t *testing.T) {
	for h, want := range map[int32]int32{12: 4, 24: 4, 48: 8, 60: 10, 120: 20} {
		if got := foldSize(h); got != want {
			t.Errorf("key %d px: fold %d, want %d", h, got, want)
		}
	}
}

// The loop redraws once when the hint changes, not before and not again
func TestHoldHintRedrawsOnce(t *testing.T) {
	cfg := DefaultConfig()
	now := time.Unix(1000, 0)
	app := &App{config: cfg, visible: true, kb: NewKeyboardState(LayoutQWERTY), rend: &Renderer{}}
	app.now = func() time.Time { return now }
	app.kb.now = app.clock
	cursorOn(t, app.kb, "Super")
	app.kb.StartLongPress()
	start := now
	for _, step := range []struct {
		at    time.Duration
		dirty bool
	}{{100 * time.Millisecond, false}, {holdHintDelay(cfg.Gamepad.LongPressMs), true}, {holdHintDelay(cfg.Gamepad.LongPressMs) + 50*time.Millisecond, false}} {
		now = start.Add(step.at)
		app.rend.dirtyFrames = 0
		app.checkTimers()
		if got := app.rend.dirtyFrames > 0; got != step.dirty {
			t.Errorf("at %v: redraw %v, want %v", step.at, got, step.dirty)
		}
	}
}
