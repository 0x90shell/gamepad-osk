package main

import (
	"encoding/binary"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func cursorOn(t *testing.T, kb *KeyboardState, label string) {
	t.Helper()
	for r, row := range kb.Layout {
		for c, key := range row {
			if key.Label == label {
				kb.CursorRow, kb.CursorCol = r, c
				return
			}
		}
	}
	t.Fatalf("no key %q in the layout", label)
}

// The Alt+Tab auto release comes at 3 s of idle, not before.
func TestCheckAltTabTimeoutEdges(t *testing.T) {
	cases := []struct {
		idle time.Duration
		want bool
	}{
		{0, false},
		{2500 * time.Millisecond, false},
		{3500 * time.Millisecond, true},
		{30 * time.Second, true},
	}
	for _, c := range cases {
		kb := NewKeyboardState(LayoutQWERTY)
		kb.AltTabHeld = true
		kb.AltTabLastTab = time.Now().Add(-c.idle)
		got := kb.CheckAltTabTimeout(nil)
		if got != c.want || kb.AltTabHeld == c.want {
			t.Errorf("idle %v: released=%v held=%v, want released=%v", c.idle, got, kb.AltTabHeld, c.want)
		}
	}
	// Not held: nothing to release.
	kb := NewKeyboardState(LayoutQWERTY)
	kb.AltTabLastTab = time.Now().Add(-time.Hour)
	if kb.CheckAltTabTimeout(nil) {
		t.Error("released Alt although it was not held")
	}
}

// A restart puts the cursor back on its key, also when a new layout moved it; bad or gone: the first key
func TestRestoreCursor(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	home := [2]int{kb.CursorRow, kb.CursorCol}
	for name, layout := range map[string][][]KeyDef{"us": LayoutQWERTY, "de": layoutQWERTZ, "uk": layoutUK, "fr": layoutAZERTY} {
		for r, row := range layout {
			for c := range row {
				kb := NewKeyboardState(layout)
				kb.CursorRow, kb.CursorCol = r, c
				next := NewKeyboardState(layout)
				next.restoreCursor(kb.cursorSpot())
				if next.CursorRow != r || next.CursorCol != c {
					t.Errorf("%s %s: back at %d,%d, want %d,%d", name, row[c].Label, next.CursorRow, next.CursorCol, r, c)
				}
			}
		}
	}
	cursorOn(t, kb, themeKeyLabel)
	short := slices.Clone(LayoutQWERTY)
	last := len(short) - 1
	short[last] = short[last][2:]
	moved := NewKeyboardState(short)
	moved.restoreCursor(kb.cursorSpot())
	if got := moved.CurrentKey().Label; got != themeKeyLabel {
		t.Errorf("Theme two columns to the left: cursor on %s", got)
	}
	for _, spot := range []string{"", "x", "5", "9,0", "-1,0", "0,9999"} {
		kb := NewKeyboardState(LayoutQWERTY)
		kb.restoreCursor(spot)
		if [2]int{kb.CursorRow, kb.CursorCol} != home {
			t.Errorf("%q: cursor at %d,%d, want the first key", spot, kb.CursorRow, kb.CursorCol)
		}
	}
}

// A Tab press restarts the idle time.
func TestAltTabPressRestartsTimeout(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	cursorOn(t, kb, "AltTab")
	kb.PressCurrent(nil)
	if !kb.AltTabHeld {
		t.Fatal("AltTab did not hold Alt")
	}
	kb.AltTabLastTab = time.Now().Add(-2500 * time.Millisecond)
	kb.PressCurrent(nil)
	if time.Since(kb.AltTabLastTab) > time.Second {
		t.Error("a second AltTab press did not restart the idle time")
	}
	if kb.CheckAltTabTimeout(nil) {
		t.Error("Alt released 0 s after the latest Tab")
	}
}

// Opens after the threshold only, on a key with accents, once.
func TestCheckLongPressEdges(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	kb.ShiftActive = true // the popup is Shift + hold
	cursorOn(t, kb, "a")
	kb.StartLongPress()
	if !kb.LongPressActive {
		t.Fatal("StartLongPress on a did not start the timer")
	}
	if kb.CheckLongPress(500) || kb.AccentPopup != nil {
		t.Error("popup opened at 0 ms with a 500 ms threshold")
	}
	kb.LongPressStart = time.Now().Add(-400 * time.Millisecond)
	if kb.CheckLongPress(500) {
		t.Error("popup opened at 400 ms with a 500 ms threshold")
	}
	kb.LongPressStart = time.Now().Add(-600 * time.Millisecond)
	if !kb.CheckLongPress(500) || kb.AccentPopup == nil || kb.LongPressActive {
		t.Errorf("no popup at 600 ms: popup %v, active %v", kb.AccentPopup, kb.LongPressActive)
	}
	if kb.CheckLongPress(500) {
		t.Error("CheckLongPress reported a second open for one press")
	}
	if kb.AccentPopup == nil {
		t.Fatal("no popup to check")
	}
	if len(kb.AccentPopup.Accents) != len(accentA) || kb.AccentPopup.Selected != 0 {
		t.Errorf("popup holds %d accents, selected %d; want %d and 0", len(kb.AccentPopup.Accents), kb.AccentPopup.Selected, len(accentA))
	}

	// A key without accents never starts the timer.
	kb2 := NewKeyboardState(LayoutQWERTY)
	cursorOn(t, kb2, "q")
	kb2.StartLongPress()
	if kb2.LongPressActive {
		t.Error("StartLongPress on q (no accents) started the timer")
	}
	// A canceled press never opens.
	kb.CloseAccentPopup()
	cursorOn(t, kb, "a")
	kb.StartLongPress()
	kb.LongPressStart = time.Now().Add(-time.Second)
	kb.CancelLongPress()
	if kb.CheckLongPress(500) {
		t.Error("popup opened after CancelLongPress")
	}
}

// If the cursor moved to a key without accents, nothing opens.
func TestCheckLongPressCursorMovedOff(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	cursorOn(t, kb, "a")
	kb.StartLongPress()
	kb.LongPressStart = time.Now().Add(-time.Second)
	cursorOn(t, kb, "q")
	if kb.CheckLongPress(500) || kb.AccentPopup != nil {
		t.Error("popup opened for a key without accents")
	}
}

// Any key but a modifier uses up armed Ctrl, Alt and Super, app keys included.
func TestNonTypingKeysClearArmedModifiers(t *testing.T) {
	for _, c := range []struct {
		label string
		shift bool
	}{
		{"Paste", false}, {"Paste", true}, {themeKeyLabel, false}, {themeKeyLabel, true},
		{"AltTab", false}, {"↑", true}, {"↓", true}, {"q", false}, {"Undo", false}, {"Undo", true},
		{"e", true}, // popup open
	} {
		kb := NewKeyboardState(LayoutQWERTY)
		kb.CtrlActive, kb.AltActive, kb.MetaActive, kb.ShiftActive = true, true, true, c.shift
		cursorOn(t, kb, c.label)
		if c.label == "e" {
			kb.AccentPopup = &AccentPopupState{Accents: kb.CurrentKey().Accents}
		}
		kb.PressCurrent(nil)
		kb.ReleaseAltTab(nil)
		if kb.CtrlActive || kb.AltActive || kb.MetaActive {
			t.Errorf("%s (shift %v): still armed ctrl=%v alt=%v super=%v", c.label, c.shift, kb.CtrlActive, kb.AltActive, kb.MetaActive)
		}
	}
	// A modifier key adds to them instead: Ctrl then Alt are both armed.
	kb := NewKeyboardState(LayoutQWERTY)
	cursorOn(t, kb, "Ctrl")
	kb.PressCurrent(nil)
	cursorOn(t, kb, "Alt")
	kb.PressCurrent(nil)
	if !kb.CtrlActive || !kb.AltActive {
		t.Errorf("Ctrl then Alt: ctrl=%v alt=%v, want both armed", kb.CtrlActive, kb.AltActive)
	}
}

// Shift reaches Left and Right, not from Caps alone, never Esc or Delete.
func TestShiftOnArrowsEscDelete(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	names := keyNames()
	for _, c := range []struct {
		state       int
		label, want string
	}{
		{1, "←", "+Shift +← -← -Shift"},                // shift
		{2, "→", "+Shift +→ -→ -Shift"},                // shift held
		{9, "←", "+Shift +Ctrl +← -← -Shift -Ctrl"},    // ctrl+shift: select a word
		{3, "←", "+← -←"},                              // caps alone moves
		{1, "Del", "+Del -Del"},                        // shift
		{11, "Del", "+Ctrl +Alt +Del -Del -Ctrl -Alt"}, // ctrl+alt+shift
		{1, "Esc", "+Esc -Esc"},                        // shift
	} {
		row := comboRow(t, names, c.state, c.label)
		got := strings.TrimSpace(strings.SplitN(strings.SplitN(row, " | ", 2)[0], c.label, 2)[1])
		if got != c.want {
			t.Errorf("%s in state %s: sent %q, want %q", c.label, comboStates[c.state].name, got, c.want)
		}
	}
}

// Hiding with the popup open, a long press pending and SkipPress set leaves a clean state.
func TestHideClearsAccentPopupAndLongPress(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	cursorOn(t, kb, "a")
	kb.AccentPopup = &AccentPopupState{Accents: accentA, Selected: 2}
	kb.LongPressActive = true
	kb.SkipPress = true
	app.togglePending = true
	app.applyToggle()
	if app.visible {
		t.Fatal("did not hide")
	}
	if kb.AccentPopup != nil || kb.LongPressActive || kb.SkipPress {
		t.Errorf("after hide: popup %v, long press %v, skip %v; want all clear", kb.AccentPopup, kb.LongPressActive, kb.SkipPress)
	}
}

// A pending long press must not open a popup after a hide.
func TestHidePendingLongPressDoesNotOpenPopup(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	kb.ShiftActive = true
	cursorOn(t, kb, "a")
	kb.StartLongPress()
	app.togglePending = true
	app.applyToggle()
	kb.LongPressStart = time.Now().Add(-time.Second) // LongPressStart uses the real clock, not app.now
	app.checkTimers()
	if kb.AccentPopup != nil {
		t.Error("the popup opened while the keyboard was hidden")
	}
}

// mode_hold_ms is Theme's hold only: an accent still opens at long_press_ms
func TestAccentKeepsLongPressMs(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	app.config.Gamepad.LongPressMs, app.config.Gamepad.ModeHoldMs = 500, 3000
	kb.ShiftActive = true
	cursorOn(t, kb, "a")
	if got := kb.HoldMs(500, 3000); got != 500 {
		t.Errorf("hold on a: %d ms, want long_press_ms 500", got)
	}
	kb.StartLongPress()
	kb.LongPressStart = time.Now().Add(-600 * time.Millisecond)
	app.checkTimers()
	if kb.AccentPopup == nil {
		t.Error("no popup at 600 ms with long_press_ms 500 and mode_hold_ms 3000")
	}
	cursorOn(t, kb, themeKeyLabel)
	if got := kb.HoldMs(500, 3000); got != 3000 {
		t.Errorf("hold on Theme: %d ms, want mode_hold_ms 3000", got)
	}
}

// No long press fires while hidden, even one left active.
func TestNoLongPressWhileHidden(t *testing.T) {
	l := newTestLoop(t)
	app, kb := l.app, l.app.kb
	kb.ShiftActive = true
	cursorOn(t, kb, "a")
	app.visible = false
	kb.StartLongPress()
	kb.LongPressStart = time.Now().Add(-time.Second)
	app.checkTimers()
	if kb.AccentPopup != nil {
		t.Error("the popup opened while the keyboard was hidden")
	}
	// Shown, the same hold opens it.
	app.visible = true
	app.checkTimers()
	if kb.AccentPopup == nil {
		t.Error("the held hold did not open the popup once shown")
	}
}

// Labels follow the keys sent: Caps changes letters only.
func TestCapsLabels(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	key := func(label string) KeyDef {
		cursorOn(t, kb, label)
		return kb.CurrentKey()
	}
	for _, c := range []struct {
		caps, shift bool
		label, want string
	}{
		{true, false, "q", "Q"}, {true, false, "1", "1"}, {true, false, "Undo", "Undo"}, {true, false, "↑", "↑"},
		{true, true, "q", "q"}, {true, true, "1", "!"}, {true, true, "Undo", "F1"}, {true, true, "↑", "⟹"},
		{false, true, "q", "Q"}, {false, true, "1", "!"}, {false, false, "q", "q"},
	} {
		kb.CapsActive, kb.ShiftActive = c.caps, c.shift
		if got := kb.DisplayLabel(key(c.label)); got != c.want {
			t.Errorf("caps %v shift %v: %s shows %q, want %q", c.caps, c.shift, c.label, got, c.want)
		}
	}
}

// With Caps on the popup shows and types capitals. ß has no single capital.
func TestAccentPopupCaps(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	names := keyNames()
	for _, c := range []struct {
		caps          bool
		key           string
		sel           int
		label, hexcps string
	}{
		{false, "e", 1, "é", "00e9"}, {true, "e", 1, "É", "00c9"}, {true, "a", 0, "À", "00c0"},
		{true, "n", 0, "Ñ", "00d1"}, {true, "c", 0, "Ç", "00c7"}, {true, "s", 0, "ß", "00df"},
	} {
		kb := NewKeyboardState(LayoutQWERTY)
		kb.CapsActive = c.caps
		cursorOn(t, kb, c.key)
		kb.AccentPopup = &AccentPopupState{Accents: kb.CurrentKey().Accents, Selected: c.sel}
		if label, _ := kb.AccentText(kb.AccentPopup.Accents[c.sel]); label != c.label {
			t.Errorf("caps %v %s: popup shows %q, want %q", c.caps, c.key, label, c.label)
		}
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		kb.PressCurrent(&Injector{fd: pw})
		_ = pw.Close()
		data, _ := io.ReadAll(pr)
		_ = pr.Close()
		var hex []string
		on := false
		for i := 0; i+24 <= len(data); i += 24 {
			if binary.LittleEndian.Uint16(data[i+16:]) != 1 || binary.LittleEndian.Uint32(data[i+20:]) != 1 {
				continue
			}
			switch n := names[binary.LittleEndian.Uint16(data[i+18:])]; {
			case n == "u":
				on = true
			case n == "Enter":
				on = false
			case on:
				hex = append(hex, n)
			}
		}
		if got := strings.Join(hex, ""); got != c.hexcps {
			t.Errorf("caps %v %s: typed U+%s, want U+%s", c.caps, c.key, got, c.hexcps)
		}
	}
}

// A vowel tapped and held in every Shift and Caps state.
func TestVowelTapAndHold(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	names := keyNames()
	const lowE, capE = "Ctrl Shift u 0 0 e 9 Enter", "Ctrl Shift u 0 0 c 9 Enter"
	for _, c := range []struct {
		state              string
		tapShift, lt, caps bool
		hold               bool
		sent               string
		popup, shiftAfter  bool
	}{
		{"none", false, false, false, false, "e", false, false},
		{"none", false, false, false, true, "e", false, false},
		{"Shift tapped", true, false, false, false, "Shift e", false, false},
		{"Shift tapped", true, false, false, true, lowE, true, false},
		{"LT held", false, true, false, false, "Shift e", false, true},
		{"LT held", false, true, false, true, lowE, true, true},
		{"Caps", false, false, true, false, "Shift e", false, false},
		{"Caps", false, false, true, true, "Shift e", false, false},
		{"Caps + Shift tapped", true, false, true, false, "e", false, false},
		{"Caps + Shift tapped", true, false, true, true, capE, true, false},
		{"Caps + LT held", false, true, true, false, "e", false, true},
		{"Caps + LT held", false, true, true, true, capE, true, true},
	} {
		l := newTestLoop(t)
		app, kb := l.app, l.app.kb
		app.config.Gamepad.LongPressMs = 5
		kb.CapsActive, kb.ShiftActive = c.caps, c.tapShift
		if c.lt {
			app.handleAction(Action{Type: ActionShiftOn}, kb, app.inj, app.rend)
		}
		cursorOn(t, kb, "e")
		app.handleAction(Action{Type: ActionPressStart}, kb, app.inj, app.rend)
		popup := false
		if c.hold {
			time.Sleep(20 * time.Millisecond) // the long press runs on the wall clock
			app.checkTimers()
			if popup = kb.AccentPopup != nil; popup {
				kb.Navigate(1, 0)
			}
		}
		app.handleAction(Action{Type: ActionPress}, kb, app.inj, app.rend)
		app.stopRepeat()
		var sent []string
		for _, ev := range l.keys() {
			if ev.value == 1 {
				sent = append(sent, names[ev.code])
			}
		}
		how := map[bool]string{false: "tap", true: "hold"}[c.hold]
		if got := strings.Join(sent, " "); got != c.sent || popup != c.popup {
			t.Errorf("%s, %s e: popup %v, sent %q; want popup %v, %q", c.state, how, popup, got, c.popup, c.sent)
		}
		if kb.ShiftActive != c.shiftAfter || kb.CapsActive != c.caps {
			t.Errorf("%s, %s e: after it Shift %v Caps %v; want Shift %v Caps %v", c.state, how, kb.ShiftActive, kb.CapsActive, c.shiftAfter, c.caps)
		}
	}
}

// Ctrl+Alt with Esc, Backspace or an F-key can strand a couch user, so nothing is sent.
// Ctrl or Alt alone still reach them.
func TestRiskyCombosBlocked(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	names := keyNames()
	for _, c := range []struct {
		state  int
		label  string
		want   string
		notice string
	}{
		{11, "Undo", "(nothing)", "Blocked Risky Combo"}, // ctrl+alt+shift
		{14, "Mute", "(nothing)", "Blocked Risky Combo"}, // ctrl+alt+super+shift
		{8, "Esc", "(nothing)", "Blocked Risky Combo"},   // ctrl+alt
		{8, "Bksp", "(nothing)", "Blocked Risky Combo"},
		{8, "Del", "+Ctrl +Alt +Del -Del -Ctrl -Alt", ""},
		{10, "SelAll", "+Alt +F4 -F4 -Alt", ""},              // alt+shift: Alt+F4
		{9, "Home", "+Ctrl +F6 -F6 -Ctrl", ""},               // ctrl+shift
		{5, "Esc", "+Ctrl +Esc -Esc -Ctrl", ""},              // ctrl
		{6, "Bksp", "+Alt +Bksp -Bksp -Alt", ""},             // alt
		{8, "Home", "+Ctrl +Alt +Home -Home -Ctrl -Alt", ""}, // ctrl+alt, no F-key
	} {
		row := comboRow(t, names, c.state, c.label)
		got := strings.TrimSpace(strings.SplitN(strings.SplitN(row, " | ", 2)[0], c.label, 2)[1])
		if got != c.want {
			t.Errorf("%s in state %s: sent %q, want %q", c.label, comboStates[c.state].name, got, c.want)
		}
		kb := NewKeyboardState(LayoutQWERTY)
		var notices []string
		kb.OnNotice = func(m string) { notices = append(notices, m) }
		s := comboStates[c.state]
		kb.ShiftActive, kb.CtrlActive, kb.AltActive, kb.MetaActive = s.shift, s.ctrl, s.alt, s.meta
		cursorOn(t, kb, c.label)
		kb.PressCurrent(nil)
		if got := strings.Join(notices, "; "); got != c.notice {
			t.Errorf("%s in state %s: status %q, want %q", c.label, s.name, got, c.notice)
		}
		if kb.CtrlActive || kb.AltActive || kb.MetaActive {
			t.Errorf("%s in state %s: armed modifiers left after the key", c.label, s.name)
		}
	}
}
