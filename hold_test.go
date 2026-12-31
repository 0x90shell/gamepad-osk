package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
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

// Super and Theme always have a hold; a vowel only while Shift is on
func TestHasHold(t *testing.T) {
	kb, _ := holdKeyboard(t)
	for _, tc := range []struct {
		label string
		shift bool
		want  bool
	}{
		{"Super", false, true}, {"Super", true, true},
		{"e", true, true}, {"e", false, false}, {"a", true, true},
		{"q", true, false}, {themeKeyLabel, false, true}, {themeKeyLabel, true, true}, {"Shift", true, false},
	} {
		kb.ShiftActive = tc.shift
		cursorOn(t, kb, tc.label)
		if got := kb.HasHold(kb.CurrentKey()); got != tc.want {
			t.Errorf("%s, Shift %v: hold %v, want %v", tc.label, tc.shift, got, tc.want)
		}
	}
}

// hint is the cursor key's hint as text: "Shift+" and a "(clock n)" mark where
// the hint has them
func hint(kb *KeyboardState) string {
	h := kb.KeyHint()
	if h == nil {
		return "<none>"
	}
	it := h[0]
	out := it.Badge.Label
	if it.Shift {
		out = "Shift+" + out
	}
	if it.Clock {
		out += fmt.Sprintf("(clock %d)", it.Fill)
	}
	out += " " + it.Label
	if it.Short != "" {
		out += " [" + it.Short + "]"
	}
	return out
}

// Every key hint: holds with a clock, Shift actions no label shows, nothing else
func TestKeyHint(t *testing.T) {
	for _, tc := range []struct {
		label             string
		shift, caps, meta bool
		mouseOff, popup   bool
		want              string
	}{
		{label: "Super", want: "A(clock 0) Super Alone"},
		{label: "Super", shift: true, want: "A(clock 0) Super Alone"},
		{label: "Super", meta: true, want: "<none>"},
		{label: "e", want: "<none>"},
		{label: "e", shift: true, want: "A(clock 0) è é ê ë [Accents]"},
		{label: "e", shift: true, caps: true, want: "A(clock 0) È É Ê Ë [Accents]"},
		{label: "a", shift: true, want: "A(clock 0) à á â ä å ã [Accents]"},
		{label: "n", shift: true, want: "A(clock 0) ñ [Accents]"},
		{label: "e", shift: true, popup: true, want: "<none>"},
		{label: "q", shift: true, want: "<none>"},
		{label: themeKeyLabel, want: "Shift+A Previous Theme"},
		{label: themeKeyLabel, shift: true, want: "A Previous Theme"},
		{label: "↑", want: "Shift+A Mouse Speed Up"},
		{label: "↓", shift: true, want: "A Mouse Speed Down"},
		{label: "↑", mouseOff: true, want: "<none>"},
		{label: "↓", shift: true, mouseOff: true, want: "<none>"},
		{label: "←", shift: true, want: "<none>"},
		{label: "Ctrl", want: "<none>"},
	} {
		kb, _ := holdKeyboard(t)
		kb.IdleHint = nil // TestIdleHint
		kb.ShiftActive, kb.CapsActive, kb.MetaActive, kb.MouseOff = tc.shift, tc.caps, tc.meta, tc.mouseOff
		if tc.popup {
			kb.AccentPopup = &AccentPopupState{Accents: accentE}
		}
		cursorOn(t, kb, tc.label)
		if got := hint(kb); got != tc.want {
			t.Errorf("%s %+v: %q, want %q", tc.label, tc, got, tc.want)
		}
	}
	kb, _ := holdKeyboard(t)
	cursorOn(t, kb, "Super")
	if kb.KeyHint()[0].Badge != kb.SuperHint[0].Badge {
		t.Error("the hint's chip is not the press button's")
	}
	kb.SuperHint, kb.IdleHint = nil, nil
	if got := hint(kb); got != "<none>" {
		t.Errorf("no press chip: %q, want none", got)
	}
}

// A key without a hint shows how to close and how to reach mouse mode. Not with hints or the mouse
// off, and not with the legend on, which says it.
func TestIdleHint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		set    func(*Config)
		daemon bool
		want   string // the first item's label; "" for none
	}{
		{"legend off", func(*Config) {}, false, "Close"},
		{"daemon", func(*Config) {}, true, "Hide"},
		{"text hints", func(c *Config) { c.Theme.KeyHints = "text" }, false, "Close"},
		{"hints off", func(c *Config) { c.Theme.KeyHints = "off" }, false, ""},
		{"mouse off", func(c *Config) { c.Mouse.Enabled = false }, false, ""},
	} {
		cfg := DefaultConfig()
		cfg.Theme.Legend = false
		kb := NewKeyboardState(LayoutQWERTY)
		padMarks(kb, cfg, ControllerProfiles[ProfileXbox], bothSticks, false)
		tc.set(&cfg) // a second call, as after a reconnect: nothing old stays
		padMarks(kb, cfg, ControllerProfiles[ProfileXbox], bothSticks, tc.daemon)
		cursorOn(t, kb, "q")
		h := kb.KeyHint()
		if tc.want == "" {
			if h != nil {
				t.Errorf("%s: hint %+v, want none", tc.name, h)
			}
			continue
		}
		if len(h) != 2 || h[0].Label != tc.want || h[0].Clock || h[1].Label != "Mouse Mode" || !h[1].Clock ||
			h[0].Badge != kb.CloseHint[0].Badge || h[1].Badge != h[0].Badge {
			t.Errorf("%s: hint %+v, want B %s, B (clock) Mouse Mode", tc.name, h, tc.want)
		}
		cursorOn(t, kb, "Super")
		if h := kb.KeyHint(); len(h) != 1 || h[0].Label != "Super Alone" {
			t.Errorf("%s, legend off: on Super %+v, want its own hint", tc.name, h)
		}
		cursorOn(t, kb, "q")
		cfg.Theme.Legend = true
		padMarks(kb, cfg, ControllerProfiles[ProfileXbox], bothSticks, tc.daemon)
		if l := kb.KeyHint(); l != nil {
			t.Errorf("%s, legend on: hint %+v, want none", tc.name, l)
		}
		cursorOn(t, kb, "Super")
		if h := kb.KeyHint(); len(h) != 1 || h[0].Label != "Super Alone" {
			t.Errorf("%s: on Super %+v, want its own hint", tc.name, h)
		}
		kb.AccentPopup = &AccentPopupState{Accents: accentE}
		if h := kb.KeyHint(); h != nil {
			t.Errorf("%s: popup open: %+v, want none", tc.name, h)
		}
	}
}

// The mouse setting reaches the keyboard with the pad's marks
func TestMouseOffFromConfig(t *testing.T) {
	for _, on := range []bool{true, false} {
		cfg := DefaultConfig()
		cfg.Mouse.Enabled = on
		kb := NewKeyboardState(LayoutQWERTY)
		padMarks(kb, cfg, ControllerProfiles[ProfileXbox], padSticks{}, false)
		if kb.MouseOff == on {
			t.Errorf("mouse enabled %v: MouseOff %v", on, kb.MouseOff)
		}
	}
}

// Up and Down show the mouse speed in their corner only while the mouse is on
func TestShiftLabelOf(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	for _, label := range []string{"↑", "↓"} {
		cursorOn(t, kb, label)
		key := kb.CurrentKey()
		kb.MouseOff = false
		if got := kb.ShiftLabelOf(key); got == "" || got != key.ShiftLabel {
			t.Errorf("%s, mouse on: %q, want %q", label, got, key.ShiftLabel)
		}
		kb.MouseOff = true
		if got := kb.ShiftLabelOf(key); got != "" {
			t.Errorf("%s, mouse off: %q, want none", label, got)
		}
	}
	// with Shift on, the face shows the arrow, not the mouse speed, while the mouse is off
	kb.ShiftActive = true
	for _, tc := range []struct {
		off  bool
		want string
	}{{false, "\u27F9"}, {true, "↑"}} {
		kb.MouseOff = tc.off
		cursorOn(t, kb, "↑")
		if got := kb.DisplayLabel(kb.CurrentKey()); got != tc.want {
			t.Errorf("Shift on Up, mouse off %v: face %q, want %q", tc.off, got, tc.want)
		}
	}
	kb.ShiftActive = false
	cursorOn(t, kb, "1")
	if got := kb.ShiftLabelOf(kb.CurrentKey()); got != "!" {
		t.Errorf("1 with the mouse off: %q, want !", got)
	}
}

// The corner shows what Shift types, but not on letters, modifiers, or a key
// Shift already changed
func TestCornerLabel(t *testing.T) {
	kb := NewKeyboardState(LayoutQWERTY)
	for _, tc := range []struct {
		label              string
		shift, caps, mouse bool
		want               string
	}{
		{"1", false, false, true, "!"},
		{"1", false, true, true, "!"},
		{"1", true, false, true, ""},
		{"[", false, false, true, "{"},
		{"q", false, false, true, ""},
		{"q", true, false, true, ""},
		{"q", false, true, true, ""},
		{"↑", false, false, true, "⟹"},
		{"↓", false, false, true, "⟾"},
		{"↑", false, false, false, ""},
		{"←", false, false, true, ""},
		{"Shift", false, false, true, ""},
	} {
		kb.ShiftActive, kb.CapsActive, kb.MouseOff = tc.shift, tc.caps, !tc.mouse
		cursorOn(t, kb, tc.label)
		if got := kb.CornerLabel(kb.CurrentKey()); got != tc.want {
			t.Errorf("%s, Shift %v, Caps %v, mouse %v: %q, want %q", tc.label, tc.shift, tc.caps, tc.mouse, got, tc.want)
		}
	}
}

// With the mouse off, Shift+Up and Shift+Down go to the PC; with it on they
// change the mouse speed and send nothing
func TestShiftArrowsMouseOff(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	for _, tc := range []struct {
		label    string
		mouseOff bool
		keys     int // key events sent
		speed    string
	}{{"↑", false, 0, "+"}, {"↓", false, 0, "-"}, {"↑", true, 4, ""}, {"↓", true, 4, ""}} {
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		kb := NewKeyboardState(LayoutQWERTY)
		speed := ""
		kb.OnSensitivityUp = func() { speed += "+" }
		kb.OnSensitivityDown = func() { speed += "-" }
		kb.ShiftActive, kb.MouseOff = true, tc.mouseOff
		cursorOn(t, kb, tc.label)
		kb.PressCurrent(&Injector{fd: pw})
		_ = pw.Close()
		data, _ := io.ReadAll(pr)
		_ = pr.Close()
		var codes []uint16
		for i := 0; i+24 <= len(data); i += 24 {
			if binary.LittleEndian.Uint16(data[i+16:]) == 1 { // EV_KEY
				codes = append(codes, binary.LittleEndian.Uint16(data[i+18:]))
			}
		}
		if len(codes) != tc.keys || speed != tc.speed {
			t.Errorf("Shift+%s, mouse off %v: keys %v, speed %q; want %d keys, speed %q",
				tc.label, tc.mouseOff, codes, speed, tc.keys, tc.speed)
		}
		if tc.mouseOff && (!slices.Contains(codes, KEY_LEFTSHIFT) || !slices.Contains(codes, uint16(kb.CurrentKey().Code))) { //nolint:gosec // G115: a key code
			t.Errorf("Shift+%s, mouse off: sent %v, want Shift and the arrow", tc.label, codes)
		}
	}
}

// Shift let go during a hold on a vowel: the key has no hold now, so it
// ends and the popup does not open
func TestHoldEndsWithShift(t *testing.T) {
	kb, now := holdKeyboard(t)
	kb.ShiftActive = true
	cursorOn(t, kb, "e")
	kb.StartLongPress()
	*now = now.Add(time.Second)
	kb.ShiftActive = false
	if kb.CheckLongPress(500) || kb.AccentPopup != nil || kb.LongPressActive {
		t.Errorf("Shift let go mid-hold: popup %v, hold %v", kb.AccentPopup, kb.LongPressActive)
	}
}

// The clock fills in even steps on holds over 1 s, each step once, never the
// last (the hold fires there); shorter holds never fill
func TestHoldFillSteps(t *testing.T) {
	for _, tc := range []struct {
		ms    int
		fills bool
	}{{500, false}, {1000, false}, {1001, true}, {2000, true}} {
		kb, now := holdKeyboard(t)
		cursorOn(t, kb, "Super")
		start := *now
		kb.StartLongPress()
		steps := 0
		for at := time.Duration(0); at < time.Duration(tc.ms)*time.Millisecond; at += time.Millisecond {
			*now = start.Add(at)
			if kb.HoldStepDue(tc.ms) {
				steps++
				want := int(at * holdSteps / (time.Duration(tc.ms) * time.Millisecond))
				if kb.HoldStep != want || kb.HoldFill() != want {
					t.Errorf("%d ms at %v: step %d fill %d, want %d", tc.ms, at, kb.HoldStep, kb.HoldFill(), want)
				}
				if !kb.NextHoldStep(tc.ms).After(*now) {
					t.Errorf("%d ms at %v: next step %v not after now", tc.ms, at, kb.NextHoldStep(tc.ms).Sub(start))
				}
			}
		}
		if want := map[bool]int{false: 0, true: holdSteps - 1}[tc.fills]; steps != want {
			t.Errorf("%d ms: %d steps, want %d", tc.ms, steps, want)
		}
		// at the threshold the hold fires (checked after the step): the clock stays at the last step
		*now = start.Add(time.Duration(tc.ms) * time.Millisecond)
		if kb.HoldStepDue(tc.ms) {
			t.Errorf("%d ms: a step at the threshold, %d", tc.ms, kb.HoldStep)
		}
		if tc.fills && kb.HoldStep != holdSteps-1 {
			t.Errorf("%d ms: last step %d, want %d", tc.ms, kb.HoldStep, holdSteps-1)
		}
		if got := kb.KeyHint()[0].Fill; got != kb.HoldStep {
			t.Errorf("%d ms: hint fill %d, want %d", tc.ms, got, kb.HoldStep)
		}
	}
	if holdFills(1000) || !holdFills(1001) {
		t.Error("the fill starts above 1000 ms")
	}
}

// The fill belongs to the held key: none elsewhere, none after the hold
func TestHoldFillResets(t *testing.T) {
	kb, now := holdKeyboard(t)
	kb.ShiftActive = true
	cursorOn(t, kb, "e")
	kb.StartLongPress()
	*now = now.Add(time.Second)
	if !kb.HoldStepDue(2000) || kb.HoldFill() != holdSteps/2 {
		t.Fatalf("e at 1 s of 2 s: fill %d, want %d", kb.HoldFill(), holdSteps/2)
	}
	cursorOn(t, kb, "a")
	*now = now.Add(300 * time.Millisecond) // the step would move on here
	if kb.HoldFill() != 0 || kb.HoldStepDue(2000) {
		t.Errorf("moved to a: fill %d, want 0 and no step", kb.HoldFill())
	}
	if got := hint(kb); got != "A(clock 0) à á â ä å ã [Accents]" {
		t.Errorf("moved to a: %q", got)
	}
	kb.CheckLongPress(2000)
	if kb.LongPressActive || kb.HoldStep != 0 {
		t.Error("hold or fill kept after the cursor moved")
	}
	kb.StartLongPress()
	*now = now.Add(1500 * time.Millisecond)
	kb.HoldStepDue(2000)
	kb.CancelLongPress()
	if kb.HoldStep != 0 || kb.HoldFill() != 0 {
		t.Errorf("released: step %d", kb.HoldStep)
	}
	kb.StartLongPress()
	if kb.HoldStep != 0 {
		t.Errorf("new hold starts at step %d", kb.HoldStep)
	}
}

// The loop redraws once per fill step, also when it runs every 4 ms for a
// moving stick, and never for the fill on a short hold
func TestHoldFillRedraws(t *testing.T) {
	for _, tc := range []struct{ ms, want int }{{2000, holdSteps - 1}, {500, 0}} {
		cfg := DefaultConfig()
		cfg.Gamepad.LongPressMs = tc.ms
		now := time.Unix(1000, 0)
		app := &App{config: cfg, visible: true, kb: NewKeyboardState(LayoutQWERTY), rend: &Renderer{}}
		app.now = func() time.Time { return now }
		app.kb.now = app.clock
		cursorOn(t, app.kb, "Super")
		app.kb.StartLongPress()
		start, redraws := now, 0
		for at := time.Duration(0); at < time.Duration(tc.ms)*time.Millisecond; at += 4 * time.Millisecond {
			now = start.Add(at)
			app.rend.dirtyFrames = 0
			app.checkTimers()
			if app.rend.dirtyFrames > 0 {
				redraws++
			}
		}
		if redraws != tc.want {
			t.Errorf("%d ms hold: %d redraws, want %d", tc.ms, redraws, tc.want)
		}
	}
}

// The hold's clock takes a message down only once the hold is no tap
func TestHoldFillKeepsMessage(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gamepad.ModeHoldMs = 2000
	now := time.Unix(1000, 0)
	app := &App{config: cfg, visible: true, kb: NewKeyboardState(LayoutQWERTY), rend: &Renderer{}}
	app.now = func() time.Time { return now }
	app.kb.now = app.clock
	cursorOn(t, app.kb, "Theme")
	app.rend.Flash("Nord")
	app.kb.StartLongPress()
	now = now.Add(249 * time.Millisecond)
	app.checkTimers()
	if app.kb.HoldStep == 0 || app.rend.flashText != "Nord" {
		t.Errorf("at 249 ms: step %d, message %q; want a step and Nord", app.kb.HoldStep, app.rend.flashText)
	}
	now = now.Add(time.Millisecond)
	app.checkTimers()
	if app.rend.flashText != "" {
		t.Errorf("at 250 ms: message %q, want none", app.rend.flashText)
	}
}

// The clock: a ring, hands from 12 px up, and a pie that grows clockwise in
// even steps: no step takes ink away or adds a jump
func TestClockMask(t *testing.T) {
	const size = 24
	at := func(m []uint8, x, y int) uint8 { return m[y*size+x] }
	empty := clockMask(size, 0)
	if at(empty, size/2, 0) < 128 {
		t.Error("no ring at 12 o'clock")
	}
	if at(empty, size/2, size/2-4) < 128 || at(empty, size/2+2, size/2) < 128 {
		t.Error("no hands up and right from the center")
	}
	if at(empty, size/2, size/2-7) < 128 || at(empty, size/2+4, size/2) < 128 || at(empty, size/2+7, size/2) != 0 {
		t.Error("want a minute hand near the ring and a shorter hour hand")
	}
	if at(empty, 7, 16) != 0 {
		t.Error("an empty clock has a pie")
	}
	ink := func(m []uint8) (sum int) {
		for _, v := range m {
			sum += int(v)
		}
		return sum
	}
	// the fill starts without the hands: nothing left of 12 or past the pie's edge
	first := clockMask(size, 1)
	if at(first, size/2-1, size/2-4) != 0 || at(first, size/2+2, size/2) != 0 {
		t.Error("a hand sticks out of the first step's pie")
	}
	if at(first, size/2, 4) == 0 {
		t.Error("the first step has no pie")
	}
	last := clockMask(size, holdSteps-1)
	even := (ink(last) - ink(first)) / (holdSteps - 2)
	prev := first
	for k := 2; k < holdSteps; k++ {
		m := clockMask(size, k)
		for i := range m {
			if m[i] < prev[i] {
				t.Fatalf("step %d takes ink away at %d,%d", k, i%size, i/size)
			}
		}
		if d := ink(m) - ink(prev); d > 2*even {
			t.Errorf("step %d adds %d ink, want about %d", k, d, even)
		}
		prev = m
	}
	quarter := clockMask(size, holdSteps/4+1)
	if at(quarter, 16, 7) < 200 || at(quarter, 7, 7) != 0 || at(quarter, 7, 16) != 0 {
		t.Error("a quarter: want the upper right filled only (clockwise from 12)")
	}
	// at the end the clock is full but for the last sliver
	full := 0
	for _, v := range last {
		if v > 200 {
			full++
		}
	}
	if want := 420; full < want { // 93 % of the disk
		t.Errorf("last step: %d full pixels, want %d or more", full, want)
	}
	small := clockMask(11, 0)
	for i, v := range small {
		x, y := i%11, i/11
		if dx, dy := float64(x)+0.5-5.5, float64(y)+0.5-5.5; math.Hypot(dx, dy) < 3 && v != 0 {
			t.Fatalf("11 px clock: ink at %d,%d inside, want no hands", x, y)
		}
	}
}

// The key clock is a face button's size; without Promptfont a fifth of the
// key, at least 11 px; inside the rounded corner
func TestKeyClockPlace(t *testing.T) {
	for h, want := range map[int32]int32{40: 11, 60: 12, 120: 24} {
		if got := keyClockSize(h, 0); got != want {
			t.Errorf("key %d px, no Promptfont: clock %d, want %d", h, got, want)
		}
	}
	if got := keyClockSize(60, 17); got != 17 {
		t.Errorf("key 60 px, buttons 17 px: clock %d, want 17", got)
	}
	// small keys: the button font's floor would cover the label; a third of the key
	if got := keyClockSize(30, 17); got != 10 {
		t.Errorf("key 30 px, buttons 17 px: clock %d, want 10", got)
	}
	for _, tc := range []struct{ ink, max, want float32 }{{17, 10, 10.0 / 17}, {9, 10, 1}, {17, 0, 1}} {
		if got := inkScale(tc.ink, tc.max); got != tc.want {
			t.Errorf("inkScale(%v, %v) = %v, want %v", tc.ink, tc.max, got, tc.want)
		}
	}
	for _, tc := range []struct {
		h     int32
		round bool
		want  float32
	}{{48, false, 2}, {72, false, 3}, {48, true, 2 + keyRadius(48)*0.3}} {
		if got := markInset(tc.h, tc.round); got != tc.want {
			t.Errorf("key %d round %v: inset %v, want %v", tc.h, tc.round, got, tc.want)
		}
	}
	for _, h := range []int32{24, 48, 96} {
		if markInset(h, true) < keyRadius(h)*0.293 {
			t.Errorf("key %d: clock outside the rounded corner", h)
		}
	}
}

// On rounded keys every corner mark moves in by the clock's extra inset, rounded up to whole pixels;
// square keys keep their places
func TestCornerMarksInset(t *testing.T) {
	const x, y, w = 100, 50, 70
	for _, h := range []int32{24, 48, 59, 96} {
		if got := shiftMarkRect(x, y, w, h, false); got != (FRect{X: x, Y: y, W: w - 4, H: float32(h)}) {
			t.Errorf("key %d square: Shift mark box %+v", h, got)
		}
		if got := cornerRect(x, y, w, h, false); got != (FRect{X: x, Y: y, W: w - 3, H: float32(h - 3)}) {
			t.Errorf("key %d square: corner box %+v", h, got)
		}
		if got := chipInset(h, false); got != max32(3, h/14) {
			t.Errorf("key %d square: chip inset %d", h, got)
		}
		// text and icons move whole pixels (a fraction blurs them), rounded up to stay off the arc
		in := float32(math.Ceil(float64(markInset(h, true) - markInset(h, false))))
		if in < keyRadius(h)*0.293 {
			t.Errorf("key %d: inset %v is on the arc", h, in)
		}
		near := func(a float32) bool { return a > in-0.001 && a < in+0.001 }
		sq, rd := shiftMarkRect(x, y, w, h, false), shiftMarkRect(x, y, w, h, true)
		if !near(rd.Y-sq.Y) || !near((sq.X+sq.W)-(rd.X+rd.W)) {
			t.Errorf("key %d rounded: Shift mark moved %v down, %v left, want %v", h, rd.Y-sq.Y, (sq.X+sq.W)-(rd.X+rd.W), in)
		}
		sq, rd = cornerRect(x, y, w, h, false), cornerRect(x, y, w, h, true)
		if !near(sq.W-rd.W) || !near(sq.H-rd.H) {
			t.Errorf("key %d rounded: corner icon moved %v left, %v up, want %v", h, sq.W-rd.W, sq.H-rd.H, in)
		}
		sq, rd = altGrMarkRect(x, y, w, h, false), altGrMarkRect(x, y, w, h, true)
		if sq != (FRect{X: x + 4, Y: y, W: w - 4, H: float32(h - 2)}) || !near(rd.X-sq.X) || !near(sq.H-rd.H) || !near(sq.W-rd.W) {
			t.Errorf("key %d: AltGr mark box %+v, rounded %+v", h, sq, rd)
		}
		if got := chipInset(h, true) - chipInset(h, false); float32(got) != in {
			t.Errorf("key %d rounded: chip moved %d, want %v", h, got, in)
		}
	}
}

// The clock is drawn in the cursor's label color: readable on the cursor in every theme
func TestClockReadable(t *testing.T) {
	for name, th := range Themes {
		kb := NewKeyboardState(LayoutQWERTY)
		kb.ShiftActive = true
		cursorText := readableText(c(255, 255, 255), th.HighlightBg)
		for _, label := range []string{"Super", "e"} {
			cursorOn(t, kb, label)
			bg, _, text := keyColors(th, cursorText, kb.CurrentKey(), kb, true, false)
			if r := contrastRatio(text, bg); r < 3 {
				t.Errorf("%s, %s: clock %v on %v, contrast %.2f", name, label, text, bg, r)
			}
		}
	}
}

// The hint sits centered, moves left of a notice, and takes its short labels
// only when the full ones do not fit
func TestPlaceHint(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		w, wShort, left, right, x float32
		short, ok                 bool
	}{
		{"fits centered", 200, 100, 0, 1000, 400, false, true},
		{"pushed left of the notice", 200, 100, 0, 550, 350, false, true},
		{"right of the pills", 200, 100, 450, 1000, 450, false, true},
		{"too wide: short", 600, 100, 300, 800, 450, true, true},
		{"exact fit", 200, 100, 300, 500, 300, false, true},
		{"short, exact fit", 300, 200, 300, 500, 300, true, true},
		{"no short form, no room", 600, 600, 300, 800, 300, false, false},
		{"no room even short", 300, 250, 300, 500, 300, true, false},
		{"pills past the notice", 200, 100, 600, 550, 600, true, false},
		{"no notice, past the edge", 200, 200, 900, 996, 900, false, false},
	} {
		x, short, ok := placeHint(1000, tc.w, tc.wShort, tc.left, tc.right)
		if x != tc.x || short != tc.short || ok != tc.ok {
			t.Errorf("%s: x %v short %v ok %v, want %v %v %v", tc.name, x, short, ok, tc.x, tc.short, tc.ok)
		}
	}
}

// The clock takes the top-left corner: no key with a hold has a pad badge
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
