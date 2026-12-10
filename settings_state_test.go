package main

import (
	"slices"
	"testing"
	"time"
)

func TestSettingsStatePages(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	if s.page != pageLook || s.focused().key != "theme" {
		t.Fatalf("opens on page %d row %s", s.page, s.focused().key)
	}
	s.navigate(0, 1, false)
	s.navigate(0, 1, false)
	s.control(ctlNextPage, false)
	if s.page != pagePad || s.focused().key != "controller" {
		t.Errorf("next page: %d, focus %s", s.page, s.focused().key)
	}
	s.control(ctlPrevPage, false)
	if s.focused().key != "key_shadow" {
		t.Errorf("back on Look, focus %s, want the row left there (key_shadow)", s.focused().key)
	}
	s.control(ctlPrevPage, false)
	if s.page != pageButtons {
		t.Errorf("before the first page: %d, want it wraps to Buttons", s.page)
	}
	s.control(ctlNextPage, false)
	if s.page != pageLook {
		t.Errorf("after the last page: %d, want Look", s.page)
	}
	for range 20 {
		s.navigate(0, -1, false)
	}
	if s.focus[s.page] != 0 {
		t.Errorf("up past the top: row %d", s.focus[s.page])
	}
	for range 20 {
		s.navigate(0, 1, false)
	}
	if s.focus[s.page] != len(s.pageRows())-1 {
		t.Errorf("down past the end: row %d of %d", s.focus[s.page], len(s.pageRows()))
	}
}

func TestSettingsStateChange(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	s.control(ctlConfirm, false)
	if s.cfg.Theme.Name == s.orig.Theme.Name || !s.changed() {
		t.Error("confirm on Theme did not change it")
	}
	s.navigate(-1, 0, false)
	if s.changed() {
		t.Error("one step back: still changed")
	}
	s.focus[pageLook] = slices.IndexFunc(s.pageRows(), func(r settingsRow) bool { return r.key == "opacity" })
	s.cfg.Window.Opacity = 0.8
	s.navigate(1, 0, true)
	if s.cfg.Window.Opacity != 0.81 {
		t.Errorf("fine step: %v", s.cfg.Window.Opacity)
	}
	s.navigate(1, 0, false)
	if s.cfg.Window.Opacity != 0.85 {
		t.Errorf("step: %v", s.cfg.Window.Opacity)
	}
	s.control(ctlSave, false)
	if s.note == "" {
		t.Error("Save gives no note")
	}
	s.navigate(1, 0, false)
	if s.note != "" {
		t.Error("the note stays after a change")
	}
	s.control(ctlBack, false)
	if !s.closing {
		t.Error("back does not close")
	}
}

// Every action a swap moved is tagged until Save, not only the last
func TestSettingsStateMoved(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	s.page = pageButtons
	s.focus[pageButtons] = 0     // press, on a
	s.control(ctlConfirm, false) // press to b: close takes a
	if !s.moved["close"] || s.moved["press"] {
		t.Errorf("after press a->b: moved %v, want close only", s.moved)
	}
	s.focus[pageButtons] = 2 // backspace, on x
	s.navigate(-1, 0, false) // backspace to b? to the button before x
	if len(s.moved) < 2 || !s.moved["close"] {
		t.Errorf("after a second swap: moved %v, want both kept", s.moved)
	}
}

func TestKeyInput(t *testing.T) {
	for _, tc := range []struct {
		sym  uint32
		mod  uint16
		want settingsInput
	}{
		{sdlkUp, 0, settingsInput{dy: -1}},
		{sdlkDown, 0, settingsInput{dy: 1}},
		{sdlkLeft, 0, settingsInput{dx: -1}},
		{sdlkRight, sdlKmodShift, settingsInput{dx: 1, fine: true}},
		{sdlkReturn, 0, settingsInput{ctl: ctlConfirm}},
		{sdlkKPEnter, 0, settingsInput{ctl: ctlConfirm}},
		{sdlkSpace, 0, settingsInput{ctl: ctlConfirm}},
		{sdlkEscape, 0, settingsInput{ctl: ctlBack}},
		{sdlkTab, 0, settingsInput{ctl: ctlNextPage}},
		{sdlkTab, sdlKmodShift, settingsInput{ctl: ctlPrevPage}},
		{sdlkPageDown, 0, settingsInput{ctl: ctlNextPage}},
		{sdlkPageUp, 0, settingsInput{ctl: ctlPrevPage}},
		{sdlkS, sdlKmodCtrl, settingsInput{ctl: ctlSave}},
		{sdlkS, 0, settingsInput{}},
		{'q', 0, settingsInput{}},
	} {
		if got := keyInput(tc.sym, tc.mod); got != tc.want {
			t.Errorf("key %#x mod %#x: %+v, want %+v", tc.sym, tc.mod, got, tc.want)
		}
	}
}

// The grab: only focused, never with a button held for up to 500 ms,
// let go when focus goes once every button is up
func TestSettingsGrab(t *testing.T) {
	var g settingsGrab
	t0 := time.Unix(1000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	type step struct {
		ms                         int
		open, setting, focus, held bool
		grab, ungrab               bool
	}
	for i, s := range []step{
		{0, true, true, false, false, false, false},    // not focused: no grab
		{10, true, true, true, true, false, false},     // focused, a button held: wait
		{300, true, true, true, true, false, false},    // still held
		{400, true, true, true, false, true, false},    // let go: grab
		{500, true, true, true, false, false, false},   // already grabbed
		{600, true, true, false, true, false, false},   // focus gone, held: wait
		{1200, true, true, false, true, false, true},   // 600 ms on: let go anyway
		{1300, true, true, true, true, false, false},   // focus back, held
		{1900, true, true, true, true, true, false},    // 500 ms: grab anyway
		{2000, false, true, true, false, false, false}, // pad gone: nothing held
		{2100, true, true, true, false, true, false},   // back: grab again
		{2200, true, false, true, false, false, true},  // grab off in the config: let go
	} {
		grab, ungrab := g.step(at(s.ms), s.open, s.setting, s.focus, s.held)
		if grab != s.grab || ungrab != s.ungrab {
			t.Errorf("step %d (%d ms): grab %v ungrab %v, want %v %v", i, s.ms, grab, ungrab, s.grab, s.ungrab)
		}
	}
}

func TestChooseSources(t *testing.T) {
	isolateConfig(t)
	info := map[string]string{"load": "/etc/gamepad-osk/config", "save": "/home/u/.config/gamepad-osk/config", "device": "/dev/input/event5"}
	if got := chooseSources(info, "", ""); got != (settingsSources{info["load"], info["save"], info["device"], false, 0, false}) {
		t.Errorf("from the keyboard: %+v", got)
	}
	if got := chooseSources(info, "/tmp/my.conf", "/dev/input/gp"); got != (settingsSources{"/tmp/my.conf", "/tmp/my.conf", "/dev/input/gp", true, 0, false}) {
		t.Errorf("flags win: %+v", got)
	}
	if got := chooseSources(nil, "", ""); got != (settingsSources{"", UserConfigPath(), "", false, 0, false}) {
		t.Errorf("no keyboard: %+v", got)
	}
	// the preview sizes from the keyboard's monitor and shows its daemon legend
	info["monw"], info["daemon"] = "2560", "true"
	if got := chooseSources(info, "/tmp/my.conf", ""); got.monW != 2560 || !got.daemon {
		t.Errorf("monw and daemon: %+v", got)
	}
	for _, bad := range []string{"", "0", "-5", "wide"} {
		info["monw"], info["daemon"] = bad, "false"
		if got := chooseSources(info, "", ""); got.monW != 0 || got.daemon {
			t.Errorf("monw %q, daemon false: %+v, want 0 and false", bad, got)
		}
	}
}

func TestSettingsFooter(t *testing.T) {
	names := func(items []footerItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.text)
		}
		return out
	}
	if got := settingsFooter("a", "b", true, true); got[0].text != "Change" || got[len(got)-1].text != "Fine" ||
		!got[len(got)-1].arrows || got[len(got)-1].places[0] != "x" || slices.ContainsFunc(got[:len(got)-1], func(it footerItem) bool { return it.arrows }) {
		t.Errorf("pad with west: %+v, want X with the arrows for Fine last", got)
	}
	if got := names(settingsFooter("a", "b", true, false)); slices.Contains(got, "Fine") {
		t.Errorf("pad without west: %v", got)
	}
	if it := settingsFooter("b", "a", true, true); it[0].places[0] != "b" || it[1].places[0] != "a" {
		t.Errorf("Type on b: %+v", it[:2])
	}
	if it := settingsFooter("a", "b", false, false); it[0].places[0] != "Enter" {
		t.Errorf("no pad: %+v", it)
	}
}

// Everything fits, nothing overlaps, at the common screens and the smallest unit
func TestSettingsLayout(t *testing.T) {
	for _, sz := range [][2]int32{{1280, 720}, {1366, 768}, {1920, 1080}, {3840, 2160}, {800, 480}} {
		u, w, h := settingsSize(sz[0], sz[1])
		if u < 22 || u > 72 || w > sz[0] || h > sz[1] {
			t.Errorf("%v: unit %d, window %dx%d", sz, u, w, h)
			continue
		}
		l := layoutSettings(w, h, u, len(pageLabels))
		win := irect{0, 0, w, h}
		all := append(append([]irect{l.title, l.footer, l.preview}, l.tabs...), l.rows...)
		for i, a := range all {
			if !win.contains(a) || a.W <= 0 || a.H <= 0 {
				t.Errorf("%v: rect %d %+v outside %dx%d", sz, i, a, w, h)
			}
			for j, b := range all[i+1:] {
				if a.overlaps(b) {
					t.Errorf("%v: rects %d %+v and %d %+v overlap", sz, i, a, i+1+j, b)
				}
			}
		}
		wide := layoutSettings(4*w, h, u, len(pageLabels)) // tiled across a whole screen
		if wide.rows[0].W > settingsMaxCols*u || wide.rows[0].X+wide.rows[0].W/2 != 2*w {
			t.Errorf("%v: rows %+v in a %d px wide window, want a centred column", sz, wide.rows[0], 4*w)
		}
		for i := 1; i < len(l.rows); i++ {
			if gap := l.rows[i].Y - (l.rows[i-1].Y + l.rows[i-1].H); gap != l.pad {
				t.Errorf("%v: gap %d between rows %d and %d, want %d", sz, gap, i-1, i, l.pad)
			}
		}
		if l.preview.H < 2*u {
			t.Errorf("%v: preview only %d px", sz, l.preview.H)
		}
	}
	if u, _, _ := settingsSize(1920, 1050); u < 30 {
		t.Errorf("1080p: unit %d, small text", u)
	}
}

// apply: a control wins over a move; a move with no control navigates
func TestSettingsStateApply(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	s.apply(settingsInput{dy: 1})
	if s.focus[pageLook] != 1 {
		t.Errorf("down: focus %d", s.focus[pageLook])
	}
	s.apply(settingsInput{ctl: ctlNextPage, dy: 1})
	if s.page != pagePad || s.focus[pagePad] != 0 {
		t.Errorf("next page with a move: page %d focus %d, want the page only", s.page, s.focus[pagePad])
	}
	s.apply(settingsInput{ctl: ctlBack})
	if !s.closing {
		t.Error("back did not close")
	}
}

// Focus events reach the input side, which grabs only with focus; a close
// request ends the window; keys act
func TestSettingsWindowEvents(t *testing.T) {
	w := newSettingsWindow(DefaultConfig(), settingsSources{})
	s := newSettingsState(DefaultConfig())
	rend := &Renderer{}
	w.handleEvent(sdlEvent{Type: sdlEventFocusGained}, s, rend)
	if !w.focused.Load() {
		t.Error("focus gained, not focused")
	}
	select {
	case <-w.focusCh:
	default:
		t.Error("focus gained: the input side was not woken")
	}
	w.handleEvent(sdlEvent{Type: sdlEventFocusLost}, s, rend)
	if w.focused.Load() {
		t.Error("focus lost, still focused")
	}
	select {
	case <-w.focusCh:
	default:
		t.Error("focus lost: the input side was not woken")
	}
	w.handleEvent(sdlEvent{Type: sdlEventKeyDown, Key: sdlkDown}, s, rend)
	if s.focus[pageLook] != 1 || rend.dirtyFrames == 0 {
		t.Errorf("key down: focus %d, redraw %d", s.focus[pageLook], rend.dirtyFrames)
	}
	w.handleEvent(sdlEvent{Type: sdlEventCloseRequested}, s, rend)
	if !s.closing {
		t.Error("the window's close button did not close it")
	}
}

// Many snapshots, one wake event until main has drained them
func TestSettingsWake(t *testing.T) {
	w := newSettingsWindow(DefaultConfig(), settingsSources{})
	pushes := 0
	w.push = func() bool { pushes++; return true }
	w.send(padSnapshot{})
	w.send(padSnapshot{})
	if pushes != 1 || len(w.snaps) != 2 {
		t.Errorf("two snapshots: %d pushes, %d queued; want 1, 2", pushes, len(w.snaps))
	}
	w.wakeOn.Store(false) // main woke and drains
	w.send(padSnapshot{})
	if pushes != 2 {
		t.Errorf("after the drain: %d pushes, want 2", pushes)
	}
	close(w.stop)
	for range 20 { // a full channel does not block a closing window
		w.send(padSnapshot{})
	}
}
