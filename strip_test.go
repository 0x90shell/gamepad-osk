package main

import (
	"slices"
	"testing"
	"time"
)

func legendTexts(items []LegendItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Text)
	}
	return out
}

// The strip lists the mode's buttons, most needed first; Hide or Close by daemon
func TestBuildMouseLegend(t *testing.T) {
	cfg := DefaultConfig()
	p := GetControllerProfile("xbox")
	for _, daemon := range []bool{true, false} {
		last := map[bool]string{true: "Hide", false: "Close"}[daemon]
		want := []string{"Keyboard (Hold)", "Click", "Right", "Scroll", "Back", "Forward", "Middle", "Speed", last}
		if got := legendTexts(BuildMouseLegend(cfg, "pad", p, daemon, bothSticks)); !slices.Equal(got, want) {
			t.Errorf("daemon %v: %q, want %q", daemon, got, want)
		}
	}
	items := BuildMouseLegend(cfg, "pad", p, true, bothSticks)
	chips := func(text string) []string {
		it, _ := legendItem(items, text)
		var out []string
		for _, c := range it.Chips {
			out = append(out, c.Label)
		}
		return out
	}
	table := padTable(cfg.Gamepad)
	label := func(b string) string { return buttonBadge(b, "pad", p, table).Label }
	for _, c := range []struct {
		text string
		want []string
	}{
		{"Keyboard (Hold)", []string{label("b")}},
		{"Click", []string{label("rb"), label("r3")}},
		{"Right", []string{label("lb")}},
		{"Scroll", []string{"LS"}},
		{"Back", []string{label("x")}},
		{"Forward", []string{label("y")}},
		{"Middle", []string{label("l3")}},
		{"Speed", []string{label("lt"), "D-pad"}},
		{"Hide", []string{label("b")}},
	} {
		if got := chips(c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: chips %q, want %q", c.text, got, c.want)
		}
	}
	if it, _ := legendItem(items, "Speed"); !it.Combo {
		t.Error("Speed: not shown as a combo (+)")
	}
}

// A place whose button carries a click loses its mode action, and the strip
// leaves it out (D25 A), as the mode's table does
func TestMouseLegendFollowsModeTable(t *testing.T) {
	p := GetControllerProfile("xbox")
	for _, c := range []struct {
		name    string
		set     func(b *ButtonsConfig)
		missing string
	}{
		{"left click on x", func(b *ButtonsConfig) { b.LeftClick = "x" }, "Back"},
		{"right click on y", func(b *ButtonsConfig) { b.RightClick = "y" }, "Forward"},
		{"enter on l3", func(b *ButtonsConfig) { b.Enter = "l3" }, "Middle"},
	} {
		cfg := DefaultConfig()
		c.set(&cfg.Gamepad.Buttons)
		got := legendTexts(BuildMouseLegend(cfg, "pad", p, true, bothSticks))
		if slices.Contains(got, c.missing) {
			t.Errorf("%s: %q still lists %s", c.name, got, c.missing)
		}
		if len(got) != 8 {
			t.Errorf("%s: %q, want only %s gone", c.name, got, c.missing)
		}
	}
}

// The mouse stick on the left: the wheel and middle click are on the right stick.
// No wheel stick: no Scroll, no Middle.
func TestMouseLegendSticks(t *testing.T) {
	p := GetControllerProfile("xbox")
	cfg := DefaultConfig()
	cfg.Gamepad.MouseStick = "left"
	items := BuildMouseLegend(cfg, "pad", p, true, bothSticks)
	table := padTable(cfg.Gamepad)
	if it, ok := legendItem(items, "Scroll"); !ok || it.Chips[0].Label != "RS" || it.Chips[0].Icon != iconRStick {
		t.Errorf("mouse stick left: Scroll %+v, want the right stick", it)
	}
	if it, ok := legendItem(items, "Middle"); !ok || it.Chips[0] != buttonBadge("r3", "pad", p, table) {
		t.Errorf("mouse stick left: Middle %+v, want r3", it)
	}
	if it, ok := legendItem(items, "Click"); !ok || it.Chips[len(it.Chips)-1] != buttonBadge("l3", "pad", p, table) {
		t.Errorf("mouse stick left: Click %+v, want l3 last", it)
	}
	got := legendTexts(BuildMouseLegend(DefaultConfig(), "pad", p, true, padSticks{left: false, right: true}))
	if slices.Contains(got, "Scroll") || slices.Contains(got, "Middle") {
		t.Errorf("no left stick: %q", got)
	}
	if it, _ := legendItem(BuildMouseLegend(DefaultConfig(), "text", p, true, bothSticks), "Scroll"); it.Chips[0].Icon != "" {
		t.Errorf("text hints: Scroll has an icon %+v", it.Chips[0])
	}
}

// The strip is set with legend off too; with the mouse off there is none
func TestPadMarksMouseLegend(t *testing.T) {
	p := GetControllerProfile("xbox")
	cfg := DefaultConfig()
	cfg.Theme.Legend = false
	kb := NewKeyboardState(LayoutQWERTY)
	padMarks(kb, cfg, p, bothSticks, true)
	if len(kb.MouseLegend) == 0 || kb.Legend != nil {
		t.Errorf("legend off: strip %d items, legend %d", len(kb.MouseLegend), len(kb.Legend))
	}
	cfg.Mouse.Enabled = false
	kb = NewKeyboardState(LayoutQWERTY)
	padMarks(kb, cfg, p, bothSticks, true)
	if kb.MouseLegend != nil {
		t.Errorf("mouse off: strip %q", legendTexts(kb.MouseLegend))
	}
}

// stripLine keeps one line, dropping from the end
func TestStripLine(t *testing.T) {
	items := BuildMouseLegend(DefaultConfig(), "text", GetControllerProfile("xbox"), true, bothSticks)
	m := legendMeasure{
		chip:    func(KeyBadge) int32 { return 10 },
		text:    func(s string) int32 { return int32(len(s)) * 5 }, //nolint:gosec // short
		chipGap: 4, sep: 4, textGap: 3, itemGap: 8,
	}
	full := wrapLegend(items, 1<<20, m)[0]
	if got, _ := stripLine(items, lineWidth(full, 1<<20, m), m); len(got) != len(items) {
		t.Errorf("room for all: %q", legendTexts(got))
	}
	for n := len(items) - 1; n >= 1; n-- {
		maxW := lineWidth(items[:n], 1<<20, m) // the first n at full gaps
		got, fm := stripLine(items, maxW, m)
		if len(got) < n || !slices.Equal(legendTexts(got), legendTexts(items[:len(got)])) {
			t.Errorf("room for %d: %q", n, legendTexts(got))
		}
		if lineWidth(got, maxW, fm) > maxW {
			t.Errorf("room for %d: %q is %d wide, over %d", n, legendTexts(got), lineWidth(got, maxW, fm), maxW)
		}
	}
	// too narrow for anything: the first item alone, drawn as its buttons
	if got, _ := stripLine(items, 1, m); len(got) != 1 || got[0].Text != items[0].Text {
		t.Errorf("no room: %q", legendTexts(got))
	}
}

func TestStripHeight(t *testing.T) {
	if got := stripHeight(6, 30, 24); got != 6+30+24+6 {
		t.Errorf("stripHeight = %d", got)
	}
}

// fakeStrip records the strip's window calls
type fakeStrip struct {
	sizes, layerSizes [][2]int32
	through           []bool
	ok                bool
}

func fakeStripCalls(t *testing.T) *fakeStrip {
	t.Helper()
	f := &fakeStrip{ok: true}
	rw, rl, ct := resizeWindow, resizeLayer, clickThrough
	t.Cleanup(func() { resizeWindow, resizeLayer, clickThrough = rw, rl, ct })
	resizeWindow = func(_ *Window, w, h int32) { f.sizes = append(f.sizes, [2]int32{w, h}) }
	resizeLayer = func(w, h int32) { f.layerSizes = append(f.layerSizes, [2]int32{w, h}) }
	clickThrough = func(_ *Window, on bool) bool { f.through = append(f.through, on); return f.ok }
	return f
}

// The strip: the window shrinks at its edge and lets clicks through; leaving
// brings the full keyboard back and blocks clicks again. X11 moves the window,
// layer shell resizes the surface.
func TestSetStrip(t *testing.T) {
	for _, layer := range []bool{false, true} {
		for _, top := range []bool{false, true} {
			m := fakeMoves(t, layer)
			f := fakeStripCalls(t)
			fs := false
			app := placedApp(t, top, &fs)
			app.winX, app.winW, app.fullH, app.stripH = 2562, 900, 546, 70
			app.setStrip(true)
			app.setStrip(true) // no change: no calls
			app.setStrip(false)
			name := map[bool]string{false: "X11", true: "layer"}[layer] + map[bool]string{false: " bottom", true: " top"}[top]
			if want := [][2]int32{{900, 70}, {900, 546}}; !slices.Equal(f.sizes, want) {
				t.Errorf("%s: window sizes %v, want %v", name, f.sizes, want)
			}
			if want := []bool{true, false}; !slices.Equal(f.through, want) {
				t.Errorf("%s: click-through %v, want %v", name, f.through, want)
			}
			if app.winH != 546 || app.strip {
				t.Errorf("%s: after leaving: winH %d, strip %v", name, app.winH, app.strip)
			}
			if layer {
				if want := [][2]int32{{900, 70}, {900, 546}}; !slices.Equal(f.layerSizes, want) || len(m.ys) != 0 {
					t.Errorf("%s: layer sizes %v, X11 moves %v", name, f.layerSizes, m.ys)
				}
				continue
			}
			want := []int32{1405 - 70 - 20, 1405 - 546 - 20}
			if top {
				want = []int32{20, 20}
			}
			if !slices.Equal(m.ys, want) || len(f.layerSizes) != 0 {
				t.Errorf("%s: moves %v, want %v; layer sizes %v", name, m.ys, want, f.layerSizes)
			}
		}
	}
}

// The start button moves the strip, at the strip's height
func TestTogglePositionStrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := fakeMoves(t, false)
	fakeStripCalls(t)
	fs := false
	app := placedApp(t, true, &fs)
	app.winX, app.winW, app.fullH, app.stripH = 2562, 900, 546, 70
	app.setStrip(true)
	app.togglePosition()
	if got := m.ys[len(m.ys)-1]; got != 1405-70-20 {
		t.Errorf("strip moved to the bottom at y %d, want %d", got, 1405-70-20)
	}
}

// The loop follows the mode: the strip in mouse mode, the keyboard after a hide
func TestLoopFollowsMouseMode(t *testing.T) {
	l := newTestLoop(t)
	l.app.kb.MouseMode = true
	l.pad.onRead = func() { l.app.running.Store(false) } // one pass
	l.app.loop()
	if !l.win.strip {
		t.Error("mouse mode: no strip")
	}
	l.app.togglePending = true
	l.app.running.Store(true)
	l.app.loop()
	if l.win.strip || l.app.visible {
		t.Errorf("after hide: strip %v, visible %v", l.win.strip, l.app.visible)
	}
}

// In the running app the strip follows a hold of close and a hide, and its
// window calls run on main only
func TestStripThreaded(t *testing.T) {
	l := startThreaded(t, func(app *App) { app.config.Gamepad.ModeHoldMs = 100 })
	l.pad.send(Action{Type: ActionCloseDown})
	if !waitFor(func() bool { return l.win.strip.Load() }) {
		t.Fatal("no strip after the hold")
	}
	l.pad.send(Action{Type: ActionCloseUp})
	time.Sleep(50 * time.Millisecond)
	if !l.win.strip.Load() {
		t.Error("the release after the hold left the strip")
	}
	l.app.lock.Lock()
	l.app.togglePending = true
	l.app.lock.Unlock()
	l.app.wakeInput()
	if !waitFor(func() bool { return !l.win.strip.Load() }) {
		t.Error("the strip stayed after a hide")
	}
	l.stop()
	l.win.mu.Lock()
	defer l.win.mu.Unlock()
	if len(l.win.offMain) > 0 {
		t.Errorf("window calls off the main thread: %v", l.win.offMain)
	}
}

// A pad lost in mouse mode, and the settings window taking the pad, bring the
// keyboard back in the running app: main follows the published frame
func TestStripThreadedPadLoss(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(l *threadedLoop)
	}{
		{"pad loss", func(l *threadedLoop) {
			l.pad.mu.Lock()
			l.pad.p.loseOnRead = true
			l.pad.mu.Unlock()
			l.app.wakeInput()
		}},
		{"settings grab", func(l *threadedLoop) {
			l.app.lock.Lock()
			l.app.syncPending = true
			l.app.lock.Unlock()
			l.app.wakeInput()
		}},
	} {
		l := startThreaded(t, func(app *App) { app.config.Gamepad.ModeHoldMs = 100 })
		l.pad.send(Action{Type: ActionCloseDown})
		if !waitFor(func() bool { return l.win.strip.Load() }) {
			t.Fatalf("%s: no strip after the hold", tc.name)
		}
		tc.do(l)
		if !waitFor(func() bool { return !l.win.strip.Load() }) {
			t.Errorf("%s: the strip stayed", tc.name)
		}
		l.stop()
	}
}

// A frame still in mouse mode after the hide (published late) puts no strip on the hidden window
func TestNoStripWhileHidden(t *testing.T) {
	l := newTestLoop(t)
	l.app.kb.MouseMode, l.app.visible = true, false
	l.pad.onRead = func() { l.app.running.Store(false) }
	l.app.loop()
	if l.win.strip {
		t.Error("hidden: strip set")
	}
}
