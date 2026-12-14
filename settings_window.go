package main

// The settings window (--settings): a normal window that edits the config
// with the pad, the keyboard or both, while the keyboard is held hidden.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const settingsAppID = "gamepad-osk-settings"

// padSnapshot is what the input side sends main: inputs and the pad's state
type padSnapshot struct {
	ins     []settingsInput
	open    bool
	profile ControllerProfile
	hasWest bool
	confirm string // the pad place that confirms (a, or b when Type is on b)
	back    string
	pad     previewPad // what auto picks on this pad, for the preview
}

type settingsWindow struct {
	cfg     Config   // as read: the window edits a copy in state
	file    saveFile // the file Save edits, as read
	src     settingsSources
	focused atomic.Bool
	focusCh chan struct{} // wakes the input side on a focus change
	stop    chan struct{}
	snaps   chan padSnapshot
	wakeOn  atomic.Bool // a wake event is queued: do not push another
	push    func() bool // wakes main: SDL3PushWake; tests count it
	hold    *keyboardHold
	notes   chan string // how a restart went, for main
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
	renderer, err := SDL3CreateRenderer(window)
	if err != nil {
		return err
	}
	defer SDL3DestroyRenderer(renderer)
	SDL3SetRenderVSync(renderer, 1)
	SDL3SetRenderDrawBlendMode(renderer, 1)
	fnt, err := openFonts(u)
	if err != nil {
		return err
	}
	if err := fnt.openDialogFonts(u); err != nil {
		fnt.closeFonts()
		return err
	}
	pad := settingsPad(u)
	look := windowLook(w.cfg)
	rend := NewRenderer(renderer, GetTheme(look.theme), u, pad, fnt)
	defer rend.Destroy()
	rend.keyShadow, rend.roundKeys = look.shadow, look.round
	monW := w.src.monW
	if monW <= 0 {
		mon, _ := GetPrimaryMonitor()
		monW = mon.W
	}
	prev := &preview{sdl: renderer, layout: LayoutQWERTY, dump: os.Getenv("GAMEPAD_OSK_TEST_DUMP")}
	defer prev.release() // before the renderer goes (deferred above, so it runs after)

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
	drain:
		for {
			select {
			case s := <-w.snaps:
				for _, in := range s.ins {
					state.apply(in)
				}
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
		if l := windowLook(state.orig); l != look {
			// a Save or Use File took a new look: the window wears it, as the keyboard will
			look = l
			rend.theme = GetTheme(l.theme)
			rend.setTextColors()
			rend.flushTexCache()
			rend.keyShadow, rend.roundKeys = l.shadow, l.round
			Debugf("Settings look: %s shadow=%v round=%v", l.theme, l.shadow, l.round)
			rend.MarkDirty()
		}
		if rend.dirtyFrames > 0 {
			ow, oh := SDL3GetRenderOutputSize(renderer)
			l := layoutSettings(ow, oh, u, len(pageLabels))
			if s := fmt.Sprintf("%dx%d u=%d rows=%v footer=%v preview=%v", ow, oh, u, l.rows, l.footer, l.preview); s != lastLayout {
				Debugf("Settings layout: %s", s)
				lastLayout = s
			}
			rend.dirtyFrames--
			// the preview renders to its own target first, then the window's frame
			prev.update(previewKey{cfg: pictureConfig(state.cfg), pad: snap.pad, monW: monW,
				daemon: w.src.daemon, boxW: l.preview.W, boxH: l.preview.H})
			if b := drawSettings(rend, l, state, snap); b != nil {
				if s := fmt.Sprintf("panel=%v title=%v lines=%v choices=%v", b.panel, b.title, b.lines, b.choices); s != lastBoxes {
					Debugf("Settings dialog boxes: %s", s)
					lastBoxes = s
				}
			} else {
				lastBoxes = ""
			}
			prev.draw(l.preview, state.cfg.Window.Opacity, u, rend.theme.KeyBorder)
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
	if d != dialog {
		Debugf("Settings dialog: %s", d)
	}
	return state.note, d
}

func (w *settingsWindow) handleEvent(ev sdlEvent, state *settingsState, rend *Renderer) {
	switch ev.Type {
	case sdlEventQuit: // a signal or the session ending: nothing is saved
		state.closing = true
	case sdlEventCloseRequested:
		state.requestClose()
		rend.MarkDirty()
	case sdlEventKeyDown:
		state.apply(keyInput(ev.Key, ev.Mod))
		rend.MarkDirty()
	case sdlEventFocusGained, sdlEventFocusLost:
		Debugf("Settings: focus %v", ev.Type == sdlEventFocusGained)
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
	snapshot := func() padSnapshot {
		s := padSnapshot{open: gp.Fd() >= 0, profile: gp.Profile(), hasWest: gp.HasButton("x"),
			confirm: "a", back: "b"}
		s.pad = gp.previewPad()
		if router != nil {
			s.confirm, s.back = router.confirm, router.back
		}
		return s
	}
	opened := func() {
		router = newPadRouter(gp.config.Gamepad, w.cfg.Gamepad.Buttons.Press)
		w.send(snapshot())
	}
	// a device named on the command line is used or nothing; one the keyboard
	// reported may be gone, then the usual search
	if gp.Open(w.src.device) || w.src.device != "" && !w.src.deviceFlag && gp.Open("") {
		opened()
	} else {
		log.Printf("Settings: no gamepad, the keyboard and mouse still work")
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
		if wasFocused && !focused && router != nil {
			// buttons let go while unfocused are not seen: forget the held ones
			router.fine = false
			clear(router.seen)
		}
		wasFocused = focused
		var ins []settingsInput
		if gp.Fd() >= 0 {
			for _, a := range gp.ReadEvents() {
				if !w.focused.Load() {
					continue // the pad belongs to whatever has focus
				}
				switch a.Type { //nolint:exhaustive // raw mode: the reader sends only these two
				case ActionNavigate:
					ins = append(ins, settingsInput{dx: a.DX, dy: a.DY, fine: router != nil && router.fine})
				case ActionButton:
					if router != nil {
						if c := router.button(a.Code, a.Pressed); c != ctlNone {
							ins = append(ins, settingsInput{ctl: c, fine: router.fine})
						}
					}
				}
			}
			if gp.Fd() < 0 {
				w.send(snapshot()) // the pad went away
			}
		}
		g, ug := grab.step(time.Now(), gp.Fd() >= 0, w.cfg.Gamepad.Grab, w.focused.Load(), gp.AnyButtonHeld())
		switch {
		case g:
			gp.Grab()
		case ug:
			gp.Ungrab()
		}
		if len(ins) > 0 {
			s := snapshot()
			s.ins = ins
			w.send(s)
		}
		wait := 2 * time.Second
		var ready <-chan struct{}
		if gp.Fd() >= 0 {
			// unfocused, a game's stick off centre must not make this poll every 4 ms
			if ch, ok := gp.Ready(); ok && (!gp.NeedsPolling() || !focused) {
				ready = ch
				wait = time.Minute
			} else {
				wait = 4 * time.Millisecond
			}
			if !grab.since.IsZero() {
				wait = min(wait, 20*time.Millisecond)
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
