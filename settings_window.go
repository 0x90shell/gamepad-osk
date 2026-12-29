package main

// The settings window (--settings): a normal window that edits the config
// with the pad, the keyboard or both, while the keyboard is held hidden.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const settingsAppID = "gamepad-osk-settings"

// padSnapshot is what the input side sends main: inputs and the pad's state
type padSnapshot struct {
	ins      []settingsInput
	open     bool
	profile  ControllerProfile
	hasWest  bool
	confirm  string // the pad place that confirms (a, or b when Type is on b)
	back     string
	pad      previewPad // what auto picks on this pad, for the preview
	live     padLive    // the pad now, for the pad test
	testHint bool       // the pad test's back place is held: show the hint
}

type settingsWindow struct {
	cfg      Config   // as read: the window edits a copy in state
	file     saveFile // the file Save edits, as read
	src      settingsSources
	focused  atomic.Bool
	onTest   atomic.Bool   // the pad test is shown with no dialog: its hold leaves
	focusCh  chan struct{} // wakes the input side on a focus change
	stop     chan struct{}
	snaps    chan padSnapshot
	wakeOn   atomic.Bool // a wake event is queued: do not push another
	push     func() bool // wakes main: SDL3PushWake; tests count it
	hold     *keyboardHold
	raise    func()      // brings the window to the front, with the focus; main only
	front    frontKeeper // main only
	frontAsk atomic.Bool // for main: the keyboard's toggle wants the window at the front
	notes    chan string // how a restart went, for main
}

// runSettings runs the settings window until it is closed. Returns the exit code.
func runSettings(configFlag, deviceFlag string) int {
	lock, err := settingsLock()
	if errors.Is(err, errSettingsOpen) {
		log.Printf("The settings window is already open")
		return 0
	}
	if err != nil {
		log.Printf("Error: %v", err)
		return 1
	}
	defer func() { _ = lock.Close() }() // last: the lock is held for the whole run

	var info map[string]string
	if line, err := ipcAsk("info"); err == nil {
		if info, err = parseInfo(line); err != nil {
			log.Printf("Warning: the keyboard's info: %v", err)
		}
	}
	src := chooseSources(info, configFlag, deviceFlag)
	if src.load == "" {
		src.load = configFile() // no keyboard told us: the file it would read
	}
	for _, n := range loadCustomThemes(themesDir(src.save)) {
		log.Printf("Warning: %s", n)
	}
	// the file Save will edit, read once (else the load file, else the
	// defaults); nothing is created or migrated by opening the window
	file, err := readSaveFile(src.save, src.load)
	if err != nil {
		log.Printf("Error: %v", err)
		return 1
	}
	cfg := file.cfg
	Debugf("Settings: config %q (saves to %q, exists %v), device %q", src.load, src.save, !file.created, src.device)

	hold := startKeyboardHold(holdRetry)
	defer hold.Close()
	if !hold.Held() {
		Debugf("Settings: no keyboard running")
	}

	w := newSettingsWindow(cfg, src)
	w.file = file
	w.hold = hold
	if err := w.run(); err != nil {
		log.Printf("Error: %v", err)
		return 1
	}
	return 0
}

func newSettingsWindow(cfg Config, src settingsSources) *settingsWindow {
	return &settingsWindow{cfg: cfg, src: src, focusCh: make(chan struct{}, 1),
		stop: make(chan struct{}), snaps: make(chan padSnapshot, 16), push: SDL3PushWake, notes: make(chan string, 1)}
}

// The window is the state's saveStore: the file it read, the keyboard it holds

func (w *settingsWindow) read() (saveFile, error) { return readSaveFile(w.src.save, w.src.load) }

func (w *settingsWindow) write(f saveFile, changes []configChange) error {
	return saveValuesTo(f, changes, true)
}

func (w *settingsWindow) keyboard() bool {
	return w.hold != nil && w.src.keyboardFile && (w.hold.Held() || w.hold.Restarting())
}

func (w *settingsWindow) readTheme(name string) (customTheme, error) {
	ct, _, err := readTheme(filepath.Join(themesDir(w.src.save), name+themeFileExt), name)
	return ct, err
}

func (w *settingsWindow) writeTheme(name string, ct customTheme) error {
	return writeThemeFile(themesDir(w.src.save), name, ct)
}

func (w *settingsWindow) removeTheme(name string) error {
	return removeThemeFile(themesDir(w.src.save), name)
}

func (w *settingsWindow) restart() { w.hold.Restart(w.note) }

// note hands main how a restart went; only the newest counts
func (w *settingsWindow) note(n string) {
	select {
	case <-w.notes:
	default:
	}
	select {
	case w.notes <- n:
		w.wake()
	default:
	}
}

// frontKeep and frontTries bound how a window that just came to the front
// takes the focus back: a fullscreen program under it (Steam Big Picture) may
// grab it, and without focus the pad does nothing here
const (
	frontKeep  = 2 * time.Second
	frontTries = 5
)

type frontKeeper struct {
	until time.Time
	tries int
}

func (f *frontKeeper) start(now time.Time) { f.until, f.tries = now.Add(frontKeep), frontTries }

// lost says whether to take a lost focus back
func (f *frontKeeper) lost(now time.Time) bool {
	if f.tries == 0 || !now.Before(f.until) {
		return false
	}
	f.tries--
	return true
}

// askFront has main bring the window to the front
func (w *settingsWindow) askFront() {
	w.frontAsk.Store(true)
	w.wake()
}

func (w *settingsWindow) toFront() {
	Debugf("Settings: to the front")
	w.front.start(time.Now())
	w.raise()
}

func (w *settingsWindow) run() error {
	if os.Getenv("WAYLAND_DISPLAY") != "" && os.Getenv("SDL_VIDEODRIVER") == "" {
		// a normal window: never layer-shell, never the keyboard's XWayland choice
		_ = os.Setenv("SDL_VIDEODRIVER", "wayland,x11") // x11 if the socket takes no normal window
	}
	SDL3SetHint("SDL_APP_ID", settingsAppID)
	_ = os.Setenv("SDL_APP_ID", settingsAppID)
	SDL3SetHint("SDL_VIDEO_ALLOW_SCREENSAVER", "1")
	SDL3SetHint("SDL_QUIT_ON_LAST_WINDOW_CLOSE", "0") // the close button asks about unsaved changes
	if err := SDL3Init(SDL_INIT_VIDEO); err != nil {
		return err
	}
	defer SDL3Quit()
	if SDL3RegisterWake() == 0 {
		return errors.New("SDL_RegisterEvents failed")
	}

	usable, ok := SDL3GetDisplayUsableBounds(SDL3GetPrimaryDisplay())
	if !ok {
		mon, _ := GetPrimaryMonitor()
		usable = mon
	}
	u, ww, wh := settingsSize(usable.W, usable.H)
	window, err := SDL3CreateNormalWindow("gamepad-osk settings", ww, wh)
	if err != nil {
		return err
	}
	defer SDL3DestroyWindow(window)
	w.raise = func() { SDL3RaiseWindow(window) }
	w.front.start(time.Now())
	if w.hold != nil {
		w.hold.OnRaise(w.askFront)
		defer w.hold.OnRaise(nil) // no wake once SDL is down
	}
	renderer, err := SDL3CreateRenderer(window)
	if err != nil {
		return err
	}
	defer SDL3DestroyRenderer(renderer)
	SDL3SetRenderVSync(renderer, 1)
	SDL3SetRenderDrawBlendMode(renderer, 1)
	fnt, err := openFonts(settingsFontUnit(u))
	if err != nil {
		return err
	}
	if err := fnt.openDialogFonts(u); err != nil {
		fnt.closeFonts()
		return err
	}
	pad := settingsPad(u)
	look, lookTheme := windowLook(w.cfg), windowTheme(GetTheme(w.cfg.Theme.Name))
	if lookTheme.Name != GetTheme(look.theme).Name {
		log.Printf("Warning: theme %s is too hard to read, so this window uses %s", look.theme, lookTheme.Name)
	}
	rend := NewRenderer(renderer, lookTheme, u, pad, fnt)
	defer rend.Destroy()
	rend.keyShadow, rend.roundKeys = look.shadow, look.round
	monW := w.src.monW
	if monW <= 0 {
		mon, _ := GetPrimaryMonitor()
		monW = mon.W
	}
	prev := &preview{sdl: renderer, dump: os.Getenv("GAMEPAD_OSK_TEST_DUMP")}
	defer prev.release() // before the renderer goes (deferred above, so it runs after)
	padView := &padTestView{}
	defer padView.release()

	if os.Getenv("GAMEPAD_OSK_TEST_ASSUME_FOCUS") == "1" {
		// the bench's headless compositors have no keyboard, so no focus ever comes
		w.focused.Store(true)
		log.Printf("Test setting: the window counts as focused")
	}
	state := newSettingsState(w.cfg)
	state.store = w
	snap := padSnapshot{confirm: "a", back: "b", pad: previewPad{sticks: bothSticks}} // until the pad side reports
	if w.cfg.Gamepad.Buttons.Press == "b" {
		snap.confirm, snap.back = "b", "a"
	}

	sig, sigDone := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer func() { signal.Stop(sig); close(sigDone) }()
	go func() {
		select {
		case <-sig:
			SDL3PushQuit()
		case <-sigDone:
		}
	}()

	var wg sync.WaitGroup
	wg.Go(w.inputLoop)
	defer func() {
		close(w.stop)
		wg.Wait() // the pad is let go and closed before the window goes
	}()

	lastLayout, lastNote, lastDialog, lastBoxes := "", "", "none", ""
	lastPage, lastTest, lastPopup := state.page, "", "none"
	for !state.closing {
		var ev sdlEvent
		var ok bool
		if rend.dirtyFrames > 0 {
			ev, ok = SDL3PollEventFull()
		} else {
			ev, ok = SDL3WaitEvent()
		}
		for ok {
			w.handleEvent(ev, state, rend)
			ev, ok = SDL3PollEventFull()
		}
		w.wakeOn.Store(false)
		if w.frontAsk.Swap(false) {
			w.toFront()
		}
	drain:
		for {
			select {
			case s := <-w.snaps:
				state.padReport(s.open, s.ins)
				s.ins = nil
				snap = s
				rend.MarkDirty()
			case n := <-w.notes:
				state.restarted(n)
				rend.MarkDirty()
			default:
				break drain
			}
		}
		lastNote, lastDialog = logSettingsChange(state, lastNote, lastDialog)
		lastPopup = logPopup(state, lastPopup)
		if t := state.page == pageTest && state.dialog == nil; t != w.onTest.Load() {
			w.onTest.Store(t)
			notify(w.focusCh) // the input side sends the pad as it is now
		}
		if state.page != lastPage {
			Debugf("Settings page: %s", pageLabels[state.page])
			lastPage = state.page
		}
		if s := fmt.Sprintf("held [%s] hint %v", heldNames(snap.live), snap.testHint); state.page == pageTest && s != lastTest {
			Debugf("Settings pad test: %s", s) // what a test can see lit
			lastTest = s
		}
		if l, th := windowLook(state.orig), windowTheme(state.colors.savedTheme(state.orig.Theme.Name)); l != look || th != lookTheme {
			// a Save or Use File took a new look: the window wears it, as the keyboard will
			look, lookTheme = l, th
			rend.theme = th
			rend.setTextColors()
			rend.flushTexCache()
			rend.keyShadow, rend.roundKeys = l.shadow, l.round
			Debugf("Settings look: %s shadow=%v round=%v", th.Name, l.shadow, l.round)
			rend.MarkDirty()
		}
		if rend.dirtyFrames > 0 {
			ow, oh := SDL3GetRenderOutputSize(renderer)
			l := layoutSettings(ow, oh, u, len(pageLabels))
			s := fmt.Sprintf("%dx%d u=%d rows=%v footer=%v preview=%v", ow, oh, u, l.rows, l.footer, l.preview)
			if state.page == pageTest {
				pl := layoutPadTest(padTestArea(l), u)
				s += fmt.Sprintf(" padtest=%s picture={%d %d %d %d} scale=%.3f", outlineNames[outlineFor(snap.profile.ID)],
					int32(pl.ox), int32(pl.oy), pl.picW, pl.picH, pl.scale)
			}
			if s != lastLayout {
				Debugf("Settings layout: %s", s)
				lastLayout = s
			}
			rend.dirtyFrames--
			// the preview renders to its own target first, then the window's frame
			if state.page != pageTest {
				prev.update(previewKey{cfg: pictureConfig(state.cfg), theme: GetTheme(state.cfg.Theme.Name), part: state.editedPart(), pad: snap.pad, monW: monW,
					daemon: w.src.daemon, boxW: l.preview.W, boxH: l.preview.H, screen: state.onScreen()})
			}
			if b := drawSettings(rend, l, state, snap, padView); b != nil {
				if s := fmt.Sprintf("panel=%v title=%v lines=%v choices=%v", b.panel, b.title, b.lines, b.choices); s != lastBoxes {
					Debugf("Settings dialog boxes: %s", s)
					lastBoxes = s
				}
			} else {
				lastBoxes = ""
			}
			if state.page != pageTest {
				prev.draw(l.preview, state.cfg.Window, u, rend.theme.KeyBorder)
			}
			SDL3RenderPresent(renderer)
		}
	}
	return nil
}

// logSettingsChange logs the note and the dialog when they change, so a
// test can see what the window says
func logSettingsChange(state *settingsState, note, dialog string) (string, string) {
	if state.note != note {
		Debugf("Settings note: %s", state.note)
	}
	d := "none"
	if state.dialog != nil {
		d = state.dialog.title
	}
	if state.noPad {
		d = noPadTitle // the banner covers any dialog
	}
	if d != dialog {
		Debugf("Settings dialog: %s", d)
	}
	return state.note, d
}

// logPopup logs the popup and its cursor when they change
func logPopup(state *settingsState, last string) string {
	s := "none"
	if p := state.popup; p != nil {
		s = fmt.Sprintf("%s %d", p.row.key, p.sel)
	}
	if s != last {
		Debugf("Settings popup: %s", s)
	}
	return s
}

func (w *settingsWindow) handleEvent(ev sdlEvent, state *settingsState, rend *Renderer) {
	switch ev.Type {
	case sdlEventQuit: // a signal or the session ending: nothing is saved
		state.closing = true
	case sdlEventCloseRequested:
		state.requestClose()
		rend.MarkDirty()
	case sdlEventKeyDown:
		// the window is for the pad. Esc is the way out without one
		if ev.Key == sdlkEscape && state.noPad {
			state.requestClose()
		}
	case sdlEventFocusGained, sdlEventFocusLost:
		Debugf("Settings: focus %v", ev.Type == sdlEventFocusGained)
		if ev.Type == sdlEventFocusLost && w.front.lost(time.Now()) {
			w.raise()
		}
		w.focused.Store(ev.Type == sdlEventFocusGained)
		notify(w.focusCh)
		rend.MarkDirty()
	case sdlEventExposed, sdlEventResized:
		rend.MarkDirty()
	}
}

// wake queues one wake event for main
func (w *settingsWindow) wake() {
	if w.wakeOn.CompareAndSwap(false, true) {
		w.push()
	}
}

// send hands main a snapshot, unless the window is closing
func (w *settingsWindow) send(s padSnapshot) {
	select {
	case w.snaps <- s:
		w.wake()
	case <-w.stop:
	}
}

// inputLoop owns the pad: it reads it, maps buttons by place, grabs it while
// the window has focus, and reconnects it
func (w *settingsWindow) inputLoop() {
	gp := newSettingsReader(w.cfg)
	if w.src.deviceFlag {
		gp.config.Gamepad.Device = w.src.device // reconnects try that pad only
	}
	var router *padRouter
	wasFocused := false
	var grab settingsGrab
	var test *padTest // the leave hold; it leaves only while the test is shown
	hint := false
	snapshot := func() padSnapshot {
		s := padSnapshot{open: gp.Fd() >= 0, profile: gp.Profile(), hasWest: gp.HasButton("x"),
			confirm: "a", back: "b", live: gp.live(), testHint: hint}
		s.pad = gp.previewPad()
		if router != nil {
			s.confirm, s.back = router.confirm, router.back
		}
		return s
	}
	// forget lets go of every held button: a release after a page change does nothing
	forget := func() {
		router.fine = false
		clear(router.seen)
	}
	opened := func() {
		router = newPadRouter(gp.config.Gamepad, w.cfg.Gamepad.Buttons.Press)
		test, hint = newPadTest(gp.config.Gamepad, router.back), false
		w.send(snapshot())
	}
	var lastLive padLive
	lastHint, wasTest := false, false
	// a device named on the command line is used or nothing; one the keyboard
	// reported may be gone, then the usual search
	if gp.Open(w.src.device) || w.src.device != "" && !w.src.deviceFlag && gp.Open("") {
		opened()
	} else {
		log.Printf("Settings: no gamepad. Connect one, or press Esc to close")
		w.send(snapshot())
	}
	lastTry := time.Now()
	defer func() {
		// let go only with every button up, at most grabWait
		deadline := time.Now().Add(grabWait)
		for grab.grabbed && gp.Fd() >= 0 && gp.AnyButtonHeld() && time.Now().Before(deadline) {
			gp.ReadEvents()
			time.Sleep(4 * time.Millisecond)
		}
		gp.Ungrab()
		gp.Close()
	}()
	for {
		if gp.Fd() < 0 && time.Since(lastTry) >= 2*time.Second {
			lastTry = time.Now()
			if gp.Reconnect() {
				opened()
			}
		}
		focused := w.focused.Load()
		onTest := w.onTest.Load()
		if router != nil && (wasFocused && !focused || onTest != wasTest) {
			// buttons let go while unfocused are not seen, and on a page change
			// a button held from before must not act: forget the held ones
			forget()
			test.reset()
			hint = false
		}
		fresh := onTest != wasTest // the test opened or closed: send the pad as it is
		wasFocused, wasTest = focused, onTest
		var ins []settingsInput
		leave := false
		if gp.Fd() >= 0 {
			for _, a := range gp.ReadEvents() {
				if !w.focused.Load() {
					continue // the pad belongs to whatever has focus
				}
				switch a.Type { //nolint:exhaustive // raw mode: the reader sends only these two
				case ActionNavigate:
					ins = append(ins, settingsInput{dx: a.DX, dy: a.DY, held: a.Repeat, fine: router != nil && router.fine})
				case ActionButton:
					if router != nil {
						leave = test.button(a.Code, a.Pressed, time.Now()) || leave
						if c := router.button(a.Code, a.Pressed); c != ctlNone {
							ins = append(ins, settingsInput{ctl: c, fine: router.fine})
						}
					}
				}
			}
			if gp.Fd() < 0 {
				test.reset() // a hold must not run out after the pad is gone
				hint, leave = false, false
				w.send(snapshot()) // the pad went away
			}
		}
		var next time.Time // the pad test's next deadline
		if onTest && test != nil {
			var held bool
			held, hint, next = test.tick(time.Now())
			if leave || held {
				// B's release and LB's or RB's must not act on the page left to
				ins = append(ins, settingsInput{ctl: ctlLeaveTest})
				forget()
				test.reset()
				hint, next = false, time.Time{}
			}
		}
		g, ug := grab.step(time.Now(), gp.Fd() >= 0, w.cfg.Gamepad.Grab, w.focused.Load(), gp.AnyButtonHeld())
		switch {
		case g:
			gp.Grab()
		case ug:
			gp.Ungrab()
		}
		var live padLive
		if onTest && focused {
			live = gp.live()
		}
		if len(ins) > 0 || fresh || onTest && focused && (live != lastLive || hint != lastHint) {
			s := snapshot()
			s.ins = ins
			w.send(s)
			lastLive, lastHint = live, hint
		}
		wait := 2 * time.Second
		var ready <-chan struct{}
		if gp.Fd() >= 0 {
			// unfocused, a game's stick off center must not make this poll every 4 ms
			if ch, ok := gp.Ready(); ok && (!gp.NeedsPolling() || !focused) {
				ready = ch
				wait = time.Minute
			} else {
				wait = 4 * time.Millisecond
			}
			if !grab.since.IsZero() {
				wait = min(wait, 20*time.Millisecond)
			}
			if !next.IsZero() {
				wait = min(wait, max(time.Until(next), time.Millisecond))
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-w.stop:
			t.Stop()
			return
		case <-ready:
		case <-w.focusCh:
		case <-t.C:
		}
		t.Stop()
	}
}

// settingsLook is how the window is drawn: the saved config's theme and key
// style, never the unsaved edits (the preview shows those)
type settingsLook struct {
	theme         string
	shadow, round bool
}

func windowLook(cfg Config) settingsLook {
	return settingsLook{theme: cfg.Theme.Name, shadow: cfg.Theme.KeyShadow, round: cfg.Theme.KeyStyle == "rounded"}
}

// windowTheme is the theme the window wears: t, or the default when nobody could read the rows in t
func windowTheme(t Theme) Theme {
	if unusableTheme(t) == "" {
		return t
	}
	return builtinThemes[DefaultConfig().Theme.Name]
}
