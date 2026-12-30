package main

import (
	"reflect"
	"slices"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSettingsStatePages(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	if s.page != pageLook || s.focused().key != "theme" {
		t.Fatalf("opens on page %d row %s", s.page, s.focused().key)
	}
	s.navigate(0, 1, false, false)
	s.navigate(0, 1, false, false)
	s.control(ctlNextPage, false)
	if s.page != pageColors || s.focused().key != "theme" {
		t.Fatalf("next page: page %d focus %q, want Colors on its first row", s.page, s.focused().key)
	}
	s.control(ctlNextPage, false)
	if s.page != pagePad || s.focused().key != "controller" {
		t.Errorf("next page: %d, focus %s", s.page, s.focused().key)
	}
	s.control(ctlPrevPage, false)
	s.control(ctlPrevPage, false)
	if s.focused().key != "key_shadow" {
		t.Errorf("back on Look, focus %s, want the row left there (key_shadow)", s.focused().key)
	}
	s.control(ctlPrevPage, false)
	if s.page != pageTest {
		t.Errorf("before the first page: %d, want it wraps to the pad test", s.page)
	}
	s.control(ctlNextPage, false)
	if s.page != pageLook {
		t.Errorf("after the last page: %d, want Look", s.page)
	}
	last := len(s.pageRows()) - 1
	for range 20 {
		s.apply(settingsInput{dy: -1, held: true})
	}
	if s.focus[s.page] != 0 {
		t.Errorf("up held past the top: row %d", s.focus[s.page])
	}
	s.apply(settingsInput{dy: -1})
	if s.focus[s.page] != last {
		t.Errorf("up on the top row: row %d, want the last, %d", s.focus[s.page], last)
	}
	s.apply(settingsInput{dy: 1})
	if s.focus[s.page] != 0 {
		t.Errorf("down on the last row: row %d, want the first", s.focus[s.page])
	}
	for range 20 {
		s.apply(settingsInput{dy: 1, held: true})
	}
	if s.focus[s.page] != last {
		t.Errorf("down held past the end: row %d, want %d", s.focus[s.page], last)
	}
}

func TestSettingsStateChange(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	s.navigate(1, 0, false, false)
	if s.cfg.Theme.Name == s.orig.Theme.Name || !s.changed() {
		t.Error("right on Theme did not change it")
	}
	s.navigate(-1, 0, false, false)
	if s.changed() {
		t.Error("one step back: still changed")
	}
	s.focus[pageLook] = slices.IndexFunc(s.pageRows(), func(r settingsRow) bool { return r.key == "opacity" })
	s.cfg.Window.Opacity = 0.8
	s.navigate(1, 0, true, false)
	if s.cfg.Window.Opacity != 0.81 {
		t.Errorf("fine step: %v", s.cfg.Window.Opacity)
	}
	s.navigate(1, 0, false, false)
	if s.cfg.Window.Opacity != 0.85 {
		t.Errorf("step: %v", s.cfg.Window.Opacity)
	}
	s.note = noChangesNote
	s.navigate(1, 0, false, false)
	if s.note != "" {
		t.Error("the note stays after a change")
	}
	s.control(ctlBack, false)
	if s.closing || s.dialog == nil || s.dialog.kind != dialogUnsaved {
		t.Error("back with changes does not ask")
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
	s.focus[pageButtons] = 2        // backspace, on x
	s.navigate(-1, 0, false, false) // to b: press takes x
	if len(s.moved) != 2 || !s.moved["close"] || !s.moved["press"] {
		t.Errorf("after a second swap: moved %v, want both kept", s.moved)
	}
}

// Only Esc and a click act, and only with no pad. They close at once: no pad, nobody to ask.
func TestSettingsKeys(t *testing.T) {
	w, rend := newSettingsWindow(DefaultConfig(), settingsSources{}), &Renderer{}
	press := func(noPad bool, key uint32) *settingsState {
		s := newSettingsState(DefaultConfig())
		s.noPad, s.page = noPad, pageLook
		s.cfg.Theme.Name = "nord" // unsaved
		s.dialog = &settingsDialog{kind: dialogUnsaved, choices: []string{saveChoice, backChoice}}
		w.handleEvent(sdlEvent{Type: sdlEventKeyDown, Key: key}, s, rend)
		return s
	}
	if s := press(true, sdlkEscape); !s.closing {
		t.Error("no pad: Esc did not close")
	}
	if s := press(false, sdlkEscape); s.closing || s.dialog == nil {
		t.Error("with a pad: Esc acted")
	}
	for _, noPad := range []bool{true, false} {
		s := newSettingsState(DefaultConfig())
		s.noPad = noPad
		w.handleEvent(sdlEvent{Type: sdlEventMouseDown}, s, rend)
		if s.closing != noPad {
			t.Errorf("a click, no pad %v: closing %v", noPad, s.closing)
		}
	}
	s := newSettingsState(DefaultConfig()) // nothing to save, no dialog: a close would close
	w.handleEvent(sdlEvent{Type: sdlEventKeyDown, Key: sdlkEscape}, s, rend)
	if s.closing {
		t.Error("with a pad: Esc closed the window")
	}
	for _, key := range []uint32{'\r', ' ', '\t', 's', 0x40000051} { // the last is Down
		for _, noPad := range []bool{true, false} {
			if s := press(noPad, key); s.closing || s.dialog == nil || s.page != pageLook || s.focus[pageLook] != 0 {
				t.Errorf("key %#x acted (no pad %v)", key, noPad)
			}
		}
	}
}

// A press read together with the pad's loss does nothing: B would close and
// lose the changes, Start would save. The first press after it is back acts
func TestPadReport(t *testing.T) {
	for _, in := range []settingsInput{{ctl: ctlBack}, {ctl: ctlSave}, {ctl: ctlConfirm}, {ctl: ctlNextPage}, {dx: 1}, {dy: 1}} {
		for _, dialog := range []bool{false, true} {
			s := newSettingsState(DefaultConfig())
			s.cfg.Theme.Name = "nord" // unsaved
			if dialog {
				s.requestClose()
			}
			want, page, focus := s.cfg, s.page, slices.Clone(s.focus)
			var d settingsDialog
			if dialog {
				d = *s.dialog
			}
			s.padReport(false, []settingsInput{in})
			if s.closing || s.note != "" || (s.dialog != nil) != dialog || dialog && !reflect.DeepEqual(*s.dialog, d) ||
				s.page != page || !slices.Equal(s.focus, focus) || !reflect.DeepEqual(s.cfg, want) {
				t.Errorf("no pad: %+v acted (dialog %v)", in, dialog)
			}
		}
	}
	s := newSettingsState(DefaultConfig())
	s.padReport(false, nil)
	s.padReport(true, []settingsInput{{ctl: ctlBack}})
	if s.noPad || !s.closing {
		t.Error("the pad is back: B did not close")
	}
}

// The banner says how to go on and how to close, and warns of a loss. The log
// names it, over an open dialog too
func TestNoPadBanner(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	if got := s.noPadLines(); !slices.Equal(got, []string{noPadConnect, noPadClose}) {
		t.Errorf("lines %q", got)
	}
	s.cfg.Theme.Name = "nord"
	if got := s.noPadLines(); !slices.Equal(got, []string{noPadConnect, noPadClose, noPadLoss}) {
		t.Errorf("unsaved changes: lines %q", got)
	}
	s.requestClose()
	if _, d := logSettingsChange(s, "", ""); d != s.dialog.title {
		t.Errorf("with a pad: dialog %q", d)
	}
	s.noPad = true
	if _, d := logSettingsChange(s, "", ""); d != noPadTitle {
		t.Errorf("no pad: dialog %q", d)
	}
	if f := noPadFooter(); len(f) != 1 || f[0].places[0] != "Click" || !f[0].keys {
		t.Errorf("footer %+v", f)
	}
}

// The banner covers every row, its parts inside it from top to bottom
func TestLayoutBanner(t *testing.T) {
	for sh := int32(480); sh <= 4320; sh += 60 {
		u, w, h := settingsSize(sh*16/9, sh)
		l := layoutSettings(w, h, u, len(pageLabels))
		for _, n := range []int{2, 6, 20} {
			b := layoutBanner(l, n)
			if !b.panel.contains(l.rows[0]) || !b.panel.contains(l.rows[len(l.rows)-1]) || len(b.lines) != min(n, dialogMaxLines) {
				t.Errorf("u %d, %d lines: panel %v, %d lines", u, n, b.panel, len(b.lines))
			}
			y := b.panel.Y
			for i, rc := range append([]irect{b.title}, b.lines...) {
				if !b.panel.contains(rc) || rc.Y < y {
					t.Errorf("u %d, %d lines: part %d %v in %v", u, n, i, rc, b.panel)
				}
				y = rc.Y + rc.H
			}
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
		{1099, true, true, false, true, false, false},  // 499 ms on: still waiting
		{1100, true, true, false, true, false, true},   // 500 ms on: let go anyway
		{1300, true, true, true, true, false, false},   // focus back, held
		{1799, true, true, true, true, false, false},   // 499 ms on: still waiting
		{1800, true, true, true, true, true, false},    // 500 ms on: grab anyway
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
	if got := chooseSources(info, "", ""); got != (settingsSources{info["load"], info["save"], info["device"], false, 0, false, true}) {
		t.Errorf("from the keyboard: %+v", got)
	}
	if got := chooseSources(info, "/tmp/my.conf", "/dev/input/gp"); got != (settingsSources{"/tmp/my.conf", "/tmp/my.conf", "/dev/input/gp", true, 0, false, false}) {
		t.Errorf("flags win: %+v", got)
	}
	if got := chooseSources(nil, "", ""); got != (settingsSources{"", UserConfigPath(), "", false, 0, false, false}) {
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
	if got := settingsFooter("a", "b", true, false); got[0].text != "Change" || got[len(got)-1].text != "Fine" ||
		!got[len(got)-1].arrows || got[len(got)-1].places[0] != "x" || slices.ContainsFunc(got[:len(got)-1], func(it footerItem) bool { return it.arrows }) {
		t.Errorf("pad with west: %+v, want X with the arrows for Fine last", got)
	}
	if got := names(settingsFooter("a", "b", false, false)); slices.Contains(got, "Fine") {
		t.Errorf("pad without west: %v", got)
	}
	if got := names(settingsFooter("a", "b", true, true)); !slices.Contains(got, "Revert") {
		t.Errorf("something to revert: %v", got)
	}
	if got := names(settingsFooter("a", "b", true, false)); slices.Contains(got, "Revert") {
		t.Errorf("nothing to revert: %v", got)
	}
	if it := settingsFooter("b", "a", true, false); it[0].places[0] != "b" || it[1].places[0] != "a" {
		t.Errorf("Type on b: %+v", it[:2])
	}
}

// Everything fits, nothing overlaps, at the common screens and the smallest unit
func TestSettingsLayout(t *testing.T) {
	for _, sz := range [][2]int32{{1280, 720}, {1366, 768}, {1920, 1080}, {3840, 2160}, {800, 480}} {
		u, w, h := settingsSize(sz[0], sz[1])
		if u < 18 || h > sz[1]*19/20+1 && u > 18 || h < sz[1]*92/100 && u > 18 || w > sz[0] || h > sz[1] {
			t.Errorf("%v: unit %d, window %dx%d", sz, u, w, h)
			continue
		}
		l := layoutSettings(w, h, u, len(pageLabels))
		win := irect{0, 0, w, h}
		all := append(append([]irect{l.title, l.help, l.footer, l.preview}, l.tabs...), l.rows...)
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
			t.Errorf("%v: rows %+v in a %d px wide window, want a centered column", sz, wide.rows[0], 4*w)
		}
		for i := 1; i < len(l.rows); i++ {
			if gap := l.rows[i].Y - (l.rows[i-1].Y + l.rows[i-1].H); gap != l.pad {
				t.Errorf("%v: gap %d between rows %d and %d, want %d", sz, gap, i-1, i, l.pad)
			}
		}
		// the default keyboard fills the preview's width, or nearly
		_, _, kw, kh := keyboardSize(LayoutQWERTY, sz[0], DefaultConfig())
		if got := fitPreview(kw*4, kh*4, l.preview); got.W < l.preview.W*95/100 {
			t.Errorf("%v: the keyboard is %d px wide in a preview of %d", sz, got.W, l.preview.W)
		}
	}
	// on a 4K TV the smallest text is about the keyboard legend's (30 px at the default width), and at
	// other sizes about as large for the screen
	for sh, want := range map[int32]int32{2160: 29, 1440: 19, 1080: 14} {
		u, _, h := settingsSize(sh*16/9, sh)
		if small, _ := smallFontPts(settingsFontUnit(u)); small < want || h < sh*8/10 {
			t.Errorf("%d px: small text %d px, window %d px high; want %d or more and most of the screen", sh, small, h, want)
		}
	}
}

// The window opens at settingsSize and stays so: no title bar and nothing to
// resize, as the keyboard (the layout is for that size only)
func TestSettingsWindowFlags(t *testing.T) {
	if borderless, resizable := settingsWindowFlags(); !borderless || resizable {
		t.Errorf("borderless %v, resizable %v: want a fixed window with no title bar", borderless, resizable)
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
	if s.page != pageColors || s.focus[pageColors] != 0 {
		t.Errorf("next page with a move: page %d focus %d, want the page only", s.page, s.focus[pageColors])
	}
	s.apply(settingsInput{ctl: ctlBack})
	if !s.closing {
		t.Error("back did not close")
	}
}

// Focus events reach the input side, which grabs only with focus; a close
// request ends the window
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
	w.handleEvent(sdlEvent{Type: sdlEventCloseRequested}, s, rend)
	if !s.closing {
		t.Error("the window's close button did not close it")
	}
	// with changes the close button asks; a quit (a signal) closes at once
	s = newSettingsState(DefaultConfig())
	s.cfg.Theme.Name = "nord"
	w.handleEvent(sdlEvent{Type: sdlEventCloseRequested}, s, rend)
	if s.closing || s.dialog == nil {
		t.Error("close button with changes: closed without asking")
	}
	w.handleEvent(sdlEvent{Type: sdlEventQuit}, s, rend)
	if !s.closing {
		t.Error("quit did not close")
	}
}

// A restart's note reaches main through one slot, the newest one, with a wake
func TestSettingsRestartNote(t *testing.T) {
	w := newSettingsWindow(DefaultConfig(), settingsSources{})
	pushes := 0
	w.push = func() bool { pushes++; return true }
	w.note(savedNote)
	w.wakeOn.Store(false)
	w.note(notBackNote) // main has not read the first: the newest wins, no block
	if n := <-w.notes; n != notBackNote || pushes != 2 || len(w.notes) != 0 {
		t.Errorf("note %q, %d pushes", n, pushes)
	}
}

// The dialog panel fits over the rows, its parts inside it, the choices in
// a centered row; up to 8 lines, set closer than the rows
func TestLayoutDialog(t *testing.T) {
	for u := int32(22); u <= 72; u++ {
		_, w, h := settingsSize(u*30, u*30)
		l := layoutSettings(w, h, u, len(pageLabels))
		rowsArea := irect{l.rows[0].X, l.rows[0].Y, l.rows[0].W, l.rows[len(l.rows)-1].Y + u - l.rows[0].Y}
		for _, n := range []int{0, 1, 3, 20} {
			b := layoutDialog(l, n, 3)
			if !rowsArea.contains(b.panel) {
				t.Errorf("u %d, %d lines: panel %v outside the rows %v", u, n, b.panel, rowsArea)
			}
			if len(b.lines) != min(n, 8) || len(b.choices) != 3 {
				t.Errorf("u %d, %d lines: %d lines, %d choices", u, n, len(b.lines), len(b.choices))
			}
			for i, rc := range b.lines {
				if rc.H != u*3/5 || (i > 0 && rc.Y != b.lines[i-1].Y+b.lines[i-1].H) {
					t.Errorf("u %d, %d lines: line %d at %v, want %d tall under the one above", u, n, i, rc, u*3/5)
				}
			}
			all := append([]irect{b.title}, append(b.lines, b.choices...)...)
			for i, rc := range all {
				if !b.panel.contains(rc) {
					t.Errorf("u %d, %d lines: part %d %v outside the panel %v", u, n, i, rc, b.panel)
				}
				for _, o := range all[i+1:] {
					if rc.overlaps(o) {
						t.Errorf("u %d, %d lines: %v overlaps %v", u, n, rc, o)
					}
				}
			}
			left, right := b.choices[0].X-b.panel.X, b.panel.X+b.panel.W-(b.choices[2].X+b.choices[2].W)
			if left-right > 1 || right-left > 1 {
				t.Errorf("u %d: choices not centered (%d left, %d right)", u, left, right)
			}
		}
	}
}

func TestCapLines(t *testing.T) {
	lines := make([]string, 11)
	got := capLines(lines)
	if len(got) != 8 || got[len(got)-1] != "+4 More" {
		t.Errorf("capped: %d lines, last %q", len(got), got[len(got)-1])
	}
	if got := capLines(lines[:8]); len(got) != 8 || got[len(got)-1] != "" {
		t.Errorf("fits: %q", got)
	}
}

// The dialog's text is larger than the rows' (the label font) and the small
// font; the choices a little larger than the message, the title largest
func TestDialogFontPts(t *testing.T) {
	for u := int32(18); u <= 100; u++ {
		p := dialogFontPts(u)
		title, msg, btn := p[0], p[1], p[2]
		small, _ := smallFontPts(settingsFontUnit(u))
		row := max32(12, int32(float64(settingsFontUnit(u))*0.32))
		if msg >= btn || btn >= title || msg <= small || title <= row {
			t.Errorf("u %d: title %d, message %d, choices %d (rows %d, small %d)", u, title, msg, btn, row, small)
		}
	}
	if p := dialogFontPts(34); p != [4]int32{21, 17, 19, 37} {
		t.Errorf("u 34: %v, want the chosen look [21 17 19 37]", p)
	}
}

func TestWrapWords(t *testing.T) {
	width := func(s string) int32 { return int32(len(s)) } //nolint:gosec // G115: short test strings
	for _, c := range []struct {
		text string
		want []string
	}{
		{"", nil},
		{"open /a/b: permission denied", []string{"open /a/b:", "permission", "denied"}},
		{"short", []string{"short"}},
		{"averyveryverylongword x", []string{"averyve\u2026", "x"}}, // "…" is 3 bytes here
	} {
		if got := wrapWords(c.text, 10, width); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.text, got, c.want)
		}
	}
}

// A value wider than its room is cut with an ellipsis to the longest start
// that fits (one rune at least, so a room under that still overflows). Its
// room runs to the label and a gap, and with the Moved tag, to the tag too
func TestValueRoom(t *testing.T) {
	width := func(s string) int32 { return int32(utf8.RuneCountInString(s)) } //nolint:gosec // G115: short test strings
	for _, c := range []struct {
		text string
		room int32
		want string
	}{
		{"Dark", 10, "Dark"},
		{"Solarized Dark High Contrast", 10, "Solarized\u2026"},
		{"Solarized", 1, "S\u2026"}, // one rune at least
	} {
		if got := fitText(c.text, c.room, width); got != c.want {
			t.Errorf("%q in %d: %q, want %q", c.text, c.room, got, c.want)
		}
	}
	// a 100-wide row, label 20, value area 45, tag 10, gap 4
	if got := valueRoom(100, 20, 45, 10, 4, false); got != 76 {
		t.Errorf("room without the tag %d, want 76: to the label", got)
	}
	if got := valueRoom(100, 20, 45, 10, 4, true); got != 31 {
		t.Errorf("room with the tag %d, want 31: to the tag", got)
	}
	if got := valueRoom(100, 70, 45, 10, 4, true); got != 26 {
		t.Errorf("room with the tag and a long label %d, want 26: to the label", got)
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

// The window goes to the front for the keyboard's toggle, and an overlay keeps
// the pad whatever has the keyboard focus
func TestSettingsWindowFront(t *testing.T) {
	w, rend := newSettingsWindow(DefaultConfig(), settingsSources{}), &Renderer{}
	raises, pushes := 0, 0
	w.raise = func() { raises++ }
	w.push = func() bool { pushes++; return true }
	w.askFront()
	if !w.frontAsk.Load() || pushes != 1 || raises != 0 {
		t.Errorf("a toggle: asked %v, %d wakes, %d raises; want true, 1 and 0 (main raises)", w.frontAsk.Load(), pushes, raises)
	}
	st := newSettingsState(DefaultConfig())
	w.toggled(st)
	if raises != 1 || st.closing {
		t.Errorf("%d raises, closing %v; want 1 and open", raises, st.closing)
	}
	alone := newSettingsState(DefaultConfig())
	alone.noPad = true
	w.toggled(alone)
	if !alone.closing || raises != 1 {
		t.Errorf("no pad: closing %v, %d raises; want closed, not raised", alone.closing, raises)
	}
	for _, overlay := range []bool{true, false} {
		w.overlay = overlay
		w.focused.Store(true)
		w.handleEvent(sdlEvent{Type: sdlEventFocusLost}, st, rend)
		if w.focused.Load() != overlay {
			t.Errorf("overlay %v: has the pad %v after the focus went", overlay, w.focused.Load())
		}
	}
}

// Every key the window can save is on a page, so Revert reaches it
func TestEveryKeyHasAPage(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	for _, k := range settingsKeys {
		n := 0
		for s.page = range pageLabels {
			if s.pageHas(configChange{k.section, k.key, ""}) {
				n++
			}
		}
		want := 1
		if k.section == "theme" && k.key == "name" {
			want = 2 // Look and Colors
		}
		if n != want {
			t.Errorf("%s.%s is on %d pages, want %d", k.section, k.key, n, want)
		}
	}
}

// Revert asks, puts back the shown page only, and leaves the window open
func TestRevertPage(t *testing.T) {
	orig := DefaultConfig()
	s := newSettingsState(orig)
	s.control(ctlRevert, false)
	if s.dialog != nil {
		t.Fatal("asks with nothing to revert")
	}
	s.cfg.Keys.Scale, s.cfg.Window.Opacity, s.cfg.Mouse.Sensitivity, s.cfg.Mouse.Enabled = 40, 0.6, 3, false
	assignButton(&s.cfg.Gamepad.Buttons, "backspace", "y")
	s.moved["space"] = true
	edited := s.cfg

	s.page = pagePad
	s.control(ctlRevert, false)
	if s.dialog != nil {
		t.Error("asks on a page with no change of its own")
	}
	revert := func(page int, answer settingsControl) {
		t.Helper()
		s.page = page
		s.apply(settingsInput{ctl: ctlRevert})
		if s.dialog == nil || s.dialog.title != revertTitle {
			t.Fatalf("no question: %+v", s.dialog)
		}
		s.apply(settingsInput{ctl: answer})
		if s.dialog != nil || s.closing {
			t.Fatalf("after the answer: dialog %+v, closing %v", s.dialog, s.closing)
		}
	}
	revert(pageButtons, ctlBack)
	if !reflect.DeepEqual(s.cfg, edited) {
		t.Error("Back changed something")
	}
	revert(pageButtons, ctlConfirm)
	want := edited
	want.Gamepad.Buttons = orig.Gamepad.Buttons
	if !reflect.DeepEqual(s.cfg, want) || len(s.moved) != 0 {
		t.Errorf("Buttons: %+v, moved %v; want its buttons back and the rest kept", s.cfg, s.moved)
	}
	revert(pageMouse, ctlConfirm)
	want.Mouse = orig.Mouse
	if !reflect.DeepEqual(s.cfg, want) {
		t.Errorf("Mouse: %+v, want %+v", s.cfg.Mouse, orig.Mouse)
	}
	revert(pageLook, ctlConfirm)
	if s.changed() || s.titleNote() != revertedNote {
		t.Errorf("all pages reverted: changes %v, note %q", configChanges(s.orig, s.cfg), s.titleNote())
	}
}

// The saved buttons can clash with a change on another page: nothing is
// reverted, and the window says so
func TestRevertClash(t *testing.T) {
	orig := DefaultConfig()
	orig.Mouse.Enabled = false
	orig.Gamepad.Buttons.Space = "r3" // set by hand, free with the mouse off
	if len(checkConfig(orig)) != 0 {
		t.Fatal("the original must be valid")
	}
	s := newSettingsState(orig)
	s.cfg.Gamepad.Buttons.Space, s.cfg.Mouse.Enabled = "y", true
	if len(checkConfig(s.cfg)) != 0 {
		t.Fatal("the edit must be valid")
	}
	edited := s.cfg
	s.page = pageButtons
	s.apply(settingsInput{ctl: ctlRevert})
	s.apply(settingsInput{ctl: ctlConfirm})
	if s.dialog == nil || s.dialog.title != notRevertTitle || !reflect.DeepEqual(s.cfg, edited) {
		t.Errorf("dialog %+v, config changed %v", s.dialog, !reflect.DeepEqual(s.cfg, edited))
	}
}

// The control line wears Button Hints at once; off keeps names
func TestFooterBadges(t *testing.T) {
	cfg := DefaultConfig()
	p := GetControllerProfile(ProfileXbox360)
	for _, tc := range []struct {
		hints       string
		icon, color bool
	}{{"pad", true, false}, {"pad_color", true, true}, {"generic", true, false}, {"text", false, false}, {"off", false, false}} {
		cfg.Theme.KeyHints = tc.hints
		b := footerBadges(cfg, p)("a")
		if (b.Icon != "") != tc.icon || (b.Color.A > 0) != tc.color || b.Label == "" {
			t.Errorf("%s: %+v, want icon %v color %v and a name", tc.hints, b, tc.icon, tc.color)
		}
	}
}
