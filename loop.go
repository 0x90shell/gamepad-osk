package main

import (
	"log"
	"strconv"
	"sync"
	"time"
)

// padDevice is the part of GamepadReader the main loop uses. Tests fake it.
type padDevice interface {
	ReadEvents() []Action
	SyncQuiet() // take the pad's state as it is now, fire nothing
	Path() string
	Fd() int
	AnyButtonHeld() bool
	Grab()
	Ungrab()
	Reconnect() bool
	NeedsPolling() bool
	SetSensitivity(value int)
	SetMouseMode(on bool) // the button table and the nav stick follow the mode
	Profile() ControllerProfile
	Sticks() padSticks
}

// windowOps is what the main loop asks of the window. All calls run on the main thread. Tests fake it.
type windowOps interface {
	show()
	hide()
	quitRequested() bool // drains the SDL event queue
	layerClosed() bool   // the compositor closed the layer surface since the last call
	dropLayer()          // destroy a closed layer surface and forget its output
	reattach()           // attach the layer surface again after a close
	followFocus()        // a program started while shown becomes the one hide returns to
	setStrip(on bool)    // mouse mode's strip, or the whole keyboard
	draw(kb *KeyboardState)
}

type screen interface {
	MarkDirty()
	Flash(text string)
}

// uiSink is how the input side reaches the display and window. queuedUI hands work
// to main. directUI runs it at once (tests).
type uiSink interface {
	screen
	Notice(text string, end time.Time)
	SetTheme(t Theme)
	Later(job func()) // window, SDL and file work: runs on the main thread
}

type directUI struct{ app *App }

func (u directUI) MarkDirty()                        { u.app.rend.MarkDirty() }
func (u directUI) Flash(text string)                 { u.app.rend.Flash(text) }
func (u directUI) Notice(text string, end time.Time) { u.app.rend.Notice(text, end) }
func (u directUI) SetTheme(t Theme)                  { u.app.rend.SetTheme(t); u.app.rend.MarkDirty() }
func (u directUI) Later(job func())                  { job() }

// queuedUI queues work for main, in order. It never blocks the input side.
type queuedUI struct{ app *App }

// MarkDirty asks for a frame. It is published at the end of the input pass.
func (u queuedUI) MarkDirty() { u.app.frameDirty = true }
func (u queuedUI) Flash(text string) {
	u.Later(func() { u.app.rend.Flash(text) })
}

func (u queuedUI) Notice(text string, end time.Time) {
	u.Later(func() { u.app.rend.Notice(text, end) })
}

func (u queuedUI) SetTheme(t Theme) {
	u.Later(func() { u.app.rend.SetTheme(t); u.app.rend.MarkDirty() })
}

func (u queuedUI) Later(job func()) {
	u.app.jobs.push(job)
	u.app.wakeMain()
}

// jobQueue holds work for the main thread. push is quick, so a stuck Present can't stall input.
type jobQueue struct {
	mu   sync.Mutex
	jobs []func()
}

func (q *jobQueue) push(job func()) {
	q.mu.Lock()
	q.jobs = append(q.jobs, job)
	q.mu.Unlock()
}

func (q *jobQueue) run() {
	q.mu.Lock()
	jobs := q.jobs
	q.jobs = nil
	q.mu.Unlock()
	for _, job := range jobs {
		job()
	}
}

// sdlWindow is the real window. It is an SDL window, a layer surface on Wayland, or override-redirect on X11.
type sdlWindow struct {
	app    *App
	window *Window
	rend   *Renderer
	width  int32
}

func (w *sdlWindow) show() {
	app, cfg := w.app, w.app.config
	app.setStrip(false) // every show opens the keyboard
	if !hasLayerShell() {
		SaveFocusedWindow() // capture game window now, used by RestoreFocus on hide
	}
	if layerShellMode {
		attachLayerShellAsync(w.window, w.width, app.winH, app.posTop, app.margin, cfg.Window.PanelAvoid)
	} else {
		SDL3ShowWindow(w.window)
	}
	w.rend.MarkDirty()
	applyOpacity(w.window, w.rend, cfg.Window.Opacity) // re-apply after show
	if !isWayland {
		app.winY = app.computeY()
		SDL3SetWindowPosition(w.window, app.winX, app.winY)
		SetNoFocusHints(w.window)
		// No RestoreFocus: XMapRaised does not steal focus; calling XSetInputFocus here
		// changes _NET_ACTIVE_WINDOW to prev_focused (terminal), triggering xfce4-panel.
	}
}

func (w *sdlWindow) hide() {
	if layerShellMode {
		destroyLayerSurface()
	} else {
		SDL3HideWindow(w.window)
	}
	if !isWayland {
		ReturnFocus()
	}
}

func (w *sdlWindow) followFocus() {
	if !isWayland {
		FollowNewProgram()
	}
}

func (w *sdlWindow) quitRequested() bool {
	quit := false
	for evType, ok := SDL3PollEvent(); ok; evType, ok = SDL3PollEvent() {
		quit = w.onEvent(evType) || quit
	}
	return quit
}

// onEvent handles one window event and reports a quit. X11 with no compositor keeps no
// copy of a covered window, so what was covered must be drawn again.
func (w *sdlWindow) onEvent(evType uint32) (quit bool) {
	if evType == sdlEventExposed {
		w.rend.MarkFrame()
	}
	return evType == SDL_EVENT_QUIT
}

func (w *sdlWindow) layerClosed() bool {
	return layerShellMode && takeLayerSurfaceClosed()
}

func (w *sdlWindow) dropLayer() {
	destroyLayerSurface()
	forgetTargetOutput()
}

func (w *sdlWindow) reattach() {
	app := w.app
	attachLayerShellAsync(w.window, w.width, app.winH, app.posTop, app.margin, app.config.Window.PanelAvoid)
	w.rend.MarkDirty()
	applyOpacity(w.window, w.rend, app.config.Window.Opacity)
}

func (w *sdlWindow) setStrip(on bool) { w.app.setStrip(on) }

func (w *sdlWindow) draw(kb *KeyboardState) {
	w.rend.Draw(kb)
}

// clock is time.Now, or app.now in tests.
func (app *App) clock() time.Time {
	if app.now != nil {
		return app.now()
	}
	return time.Now()
}

func (app *App) out() uiSink {
	if app.ui == nil {
		return directUI{app}
	}
	return app.ui
}

// publish hands main a copy of the keyboard state to draw.
// Main draws its own copy, never the input side's state. IsFlashed writes to the copy.
func (app *App) publish() {
	c := *app.kb
	if c.AccentPopup != nil {
		popup := *c.AccentPopup
		c.AccentPopup = &popup
	}
	app.frame.Store(&c)
	app.frameSeq.Add(1)
	app.wakeMain()
}

func (app *App) wakeMain() {
	select {
	case app.wake <- struct{}{}:
	default:
	}
}

func (app *App) stop() {
	app.running.Store(false)
	app.wakeMain()
	app.wakeInput()
}

// quit stops the app and drops a pending restart.
func (app *App) quit() {
	app.restart.Store(false)
	app.stop()
}

// requestToggle shows or hides the keyboard on the input side's next pass. It is safe from any goroutine.
func (app *App) requestToggle() {
	app.lock.Lock()
	app.togglePending = true
	app.lock.Unlock()
	app.wakeInput()
}

func (app *App) wakeInput() {
	select {
	case app.inputWake <- struct{}{}:
	default:
	}
}

// runThreaded is the running app. Input runs on its own goroutine and the window and drawing run
// on main, so a slow Present can't delay a key.
func (app *App) runThreaded() {
	app.ui = queuedUI{app}
	app.publish()
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.inputLoop()
	}()
	app.mainLoop()
	<-done         // the input side has let go of every held key before Run closes the injector
	app.jobs.run() // config saves queued just before the exit
}

func (app *App) inputLoop() {
	for app.running.Load() {
		app.applyToggle()
		app.checkCapsLock() // before the pad: a press uses the light read in this pass
		app.pollPad()
		app.checkGrab()
		app.checkReconnect()
		app.checkTimers()
		app.expireKeyFlash()
		if app.frameDirty {
			app.frameDirty = false
			app.publish()
		}
		app.waitInput()
	}
	app.releaseHeld()
}

func (app *App) mainLoop() {
	var seen uint64
	for app.running.Load() {
		app.pollWindow()
		app.jobs.run()
		if kb := app.frame.Load(); kb != nil {
			app.win.setStrip(kb.MouseMode && app.shown) // after the jobs: a show has opened the keyboard
		}
		app.expireTextFlash()
		if s := app.frameSeq.Load(); s != seen {
			seen = s
			app.rend.MarkFrame()
		}
		if app.shown {
			before := app.rend.dirtyFrames
			if kb := app.frame.Load(); kb != nil {
				app.win.draw(kb)
			}
			app.noteShown(app.rend.dirtyFrames < before)
			// Vsync in Draw paces frames. A Draw that drew nothing waits below.
			if app.rend.dirtyFrames > 0 && app.rend.dirtyFrames < before {
				continue
			}
		}
		select {
		case <-app.wake:
		case <-time.After(app.mainWait()):
		}
	}
}

// mainWait is how long main may wait for a wake. Frames, shows and jobs wake it at once.
func (app *App) mainWait() time.Duration {
	const soon = 16 * time.Millisecond
	if !app.shown {
		return hiddenIdle
	}
	rend := app.rend
	if rend.dirtyFrames > 0 || !app.showDone {
		return soon // a frame is due, or the compositor has not let the first one out
	}
	d, now := shownIdle, app.clock()
	if rend.flashText != "" {
		d = min(d, rend.flashEnd.Sub(now))
	}
	if rend.notice != "" {
		d = min(d, rend.noticeEnd.Sub(now))
	}
	return max(d, soon)
}

// showWarn is how long a shown window may go without a frame before noteShown says so.
const showWarn = 3 * time.Second

// noteShown logs (--verbose) the first frame after a show, or that none came.
// On layer-shell a frame waits for the compositor's configure.
func (app *App) noteShown(drew bool) {
	now := app.clock()
	if app.showFrom.IsZero() {
		app.showFrom, app.showDone, app.showWarned = now, false, false
	}
	if app.showDone {
		return
	}
	waited := now.Sub(app.showFrom)
	if drew {
		// Other tools read this line.
		Debugf("Window shown: first frame %d ms after show", waited.Milliseconds())
		app.showDone = true
	} else if !app.showWarned && waited >= showWarn {
		Debugf("Window not shown: no frame drawn %v after show", showWarn)
		app.showWarned = true
	}
}

// loop is the single-goroutine loop for tests. runThreaded is the real one.
func (app *App) loop() {
	for app.running.Load() {
		app.applyToggle()
		app.checkCapsLock()
		app.pollWindow()
		app.pollPad()
		app.checkGrab()
		app.checkReconnect()
		app.checkTimers()
		app.expireFlash()
		app.win.setStrip(app.kb.MouseMode && app.visible)
		if app.visible {
			app.win.draw(app.kb)
		}
		if ms := app.sleepMs(); ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
	}
}

// applyToggle shows or hides the keyboard on a pending toggle (IPC, combo, daemon Close).
func (app *App) applyToggle() {
	app.lock.Lock()
	defer app.lock.Unlock()
	if len(app.holdWait) > 0 {
		app.applyHold()
	}
	if app.syncPending {
		// the settings window had the pad: what changed meanwhile fires nothing here
		app.syncPending = false
		app.kb.MouseMode = false
		app.pad.SetMouseMode(false) // before the sync: it reads the keyboard's table
		app.pad.SyncQuiet()
		app.endModeHold()
		app.out().MarkDirty() // main follows the frame's mode: the strip goes
	}
	if app.showPending {
		// a show wins over a pending toggle: it says how the keyboard should end up.
		// Only the settings window sends it, on close, when toggles were held off anyway.
		app.showPending = false
		app.togglePending = !app.visible
	}
	if !app.togglePending {
		return
	}
	app.togglePending = false
	if app.holds > 0 && !app.visible {
		Debugf("Show ignored: the keyboard is held")
		app.raiseHolders()
		return
	}
	app.visible = !app.visible
	if app.visible {
		app.kb.MouseMode = false // every show opens the keyboard
		app.endModeHold()
		app.ungrabPending = false
		if app.config.Gamepad.Grab {
			app.grabPending = true
			app.grabPendingUntil = app.clock().Add(500 * time.Millisecond)
		}
		app.capsKnown = false // read the light again; say "on" if it is
		app.out().MarkDirty()
		app.out().Later(func() { app.shown, app.showFrom = true, time.Time{}; app.win.show() }) // noteShown logs this show
		return
	}
	app.hideNow()
}

// applyHold hides the keyboard for new holds. They get their answer from main
// once the window is down and the grab released.
func (app *App) applyHold() {
	if app.visible && app.holds > 0 { // a hold that timed out has gone
		app.visible = false
		app.hideNow()
	}
	if app.holds > 0 && app.ungrabPending { // the settings window wants the pad now
		app.ungrab()
	}
	waiting := app.holdWait
	app.holdWait = nil
	app.out().Later(func() {
		for _, done := range waiting {
			close(done)
		}
	})
}

func (app *App) hideNow() {
	app.releaseHeld()
	app.kb.MouseMode = false
	app.endModeHold()
	// Cancel any pending grab so it can't fire after hide.
	app.grabPending = false
	if app.pad.AnyButtonHeld() {
		app.ungrabPending, app.ungrabUntil = true, app.clock().Add(grabWait)
	} else {
		app.ungrab()
	}
	app.out().MarkDirty()
	app.out().Later(func() { app.shown, app.rend.notice = false, ""; app.win.hide() }) // a lock notice is stale at the next show
}

func (app *App) ungrab() {
	app.ungrabPending = false
	app.pad.Ungrab()
}

// releaseHeld releases every modifier, key and mouse button held.
func (app *App) releaseHeld() {
	kb, inj := app.kb, app.inj
	app.stopRepeat()
	kb.CapsActive = false
	kb.ShiftActive = false
	kb.ShiftHeld = false
	kb.CtrlActive = false
	kb.AltActive = false
	kb.AltGrActive = false
	kb.MetaActive = false
	kb.CloseAccentPopup() // also ends a pending long press
	kb.SkipPress = false
	kb.ReleaseAltTab(inj)
	if inj != nil {
		inj.ReleaseKey(KEY_LEFTSHIFT)
		inj.ReleaseKey(KEY_LEFTCTRL)
		inj.ReleaseKey(KEY_LEFTALT)
		inj.ReleaseKey(KEY_LEFTMETA)
	}
	releaseMouseButtons(inj)
}

// followEvery is how often, while shown, pollWindow looks for a newly started program.
const followEvery = 250 * time.Millisecond

// pollWindow handles SDL events and a layer surface the compositor closed.
func (app *App) pollWindow() {
	if app.win.quitRequested() {
		app.stop() // the wake ends this pass's wait
	}

	// A game started while shown gets the focus back on hide (checked every followEvery)
	if now := app.clock(); app.shown && now.Sub(app.followedAt) >= followEvery {
		app.followedAt = now
		app.win.followFocus()
	}

	// Compositor closed the keyboard: show again, or hide if that keeps failing
	if app.win.layerClosed() && app.shown {
		app.win.dropLayer()
		now := app.clock()
		if reattachAfterClose(now, app.layerClosedAt) {
			log.Printf("Compositor closed the keyboard (output removed?), showing it again")
			app.win.reattach()
			app.showFrom = time.Time{} // a new surface: log its first frame too
		} else {
			log.Printf("Compositor closed the keyboard again, hiding it: press the toggle combo to show it")
			app.requestToggle()
		}
		app.layerClosedAt = now
	}
}

// pollPad reads the pad. evdev works regardless of window focus. It also lets go of held keys when the pad goes away.
func (app *App) pollPad() {
	app.pad.SetMouseMode(app.kb.MouseMode) // every way in or out of mouse mode reaches the reader here
	prevFd := app.pad.Fd()
	for _, action := range app.pad.ReadEvents() {
		app.handleAction(action, app.kb, app.inj, app.out())
	}
	if prevFd >= 0 && app.pad.Fd() < 0 {
		app.releasePadHolds(app.kb, app.inj)
		app.kb.MouseMode = false
		app.endModeHold()
		app.out().MarkDirty() // main follows the frame's mode: the strip goes
		app.out().Flash("Controller Lost")
	}
}

// checkGrab grabs or lets go once no button is held, or when the wait is over.
func (app *App) checkGrab() {
	if app.grabPending {
		if !app.pad.AnyButtonHeld() || app.clock().After(app.grabPendingUntil) {
			app.grabPending = false
			app.pad.Grab()
		}
	}
	if app.ungrabPending && (!app.pad.AnyButtonHeld() || !app.clock().Before(app.ungrabUntil)) {
		app.ungrab()
	}
}

// checkReconnect tries to reopen a lost pad, at most every 2 s.
func (app *App) checkReconnect() {
	if app.pad.Fd() >= 0 {
		return
	}
	if app.padPath != "" { // written only on this side, so read here without the lock
		app.notePadPath() // gone: IPC info must not name a node the kernel may give another device
	}
	now := app.clock()
	if now.Sub(app.reconnectLast) < 2*time.Second {
		return
	}
	app.reconnectLast = now
	if app.pad.Reconnect() {
		app.notePadPath()
		// another pad may print other names: a new frame carries them
		padMarks(app.kb, app.config, app.pad.Profile(), app.pad.Sticks(), app.daemon)
		app.out().MarkDirty()
		app.out().Flash("Controller Connected")
		if app.visible && app.config.Gamepad.Grab {
			app.pad.Grab()
		}
	}
}

// notePadPath keeps the open pad's device for IPC info, read off the input side
func (app *App) notePadPath() {
	p := app.pad.Path()
	app.lock.Lock()
	app.padPath = p
	app.lock.Unlock()
}

// checkHold does what the held key's hold is for, once it has run out
func (app *App) checkHold(hold int) {
	kb := app.kb
	if app.visible && kb.CheckLongPress(hold) {
		if kb.LoneSuper {
			kb.LoneSuper = false
			if app.inj != nil {
				app.inj.PressKey(KEY_LEFTMETA, nil)
			}
			kb.FlashKey(KEY_LEFTMETA)
			app.out().Flash("Super Pressed")
		}
		if kb.OpenSettings {
			kb.OpenSettings = false
			app.openSettings()
		}
		app.out().MarkDirty()
	}
}

// checkTimers: long press, the Alt+Tab auto-release (3 s idle) and key repeat.
func (app *App) checkTimers() {
	kb, cfg := app.kb, app.config
	hold := kb.HoldMs(cfg.Gamepad.LongPressMs, cfg.Gamepad.ModeHoldMs)
	if app.visible && kb.HoldStepDue(hold) {
		if kb.HoldStep >= holdSteps/8 {
			app.out().Flash("") // a message would cover the hint; a tap leaves it
		}
		app.out().MarkDirty()
	}
	app.checkHold(hold)
	if app.visible && !app.closeAt.IsZero() && !app.closeTapOnly {
		app.checkModeHold()
	}
	if kb.CheckAltTabTimeout(app.inj) {
		app.out().MarkDirty()
	}
	if app.repeatAction == ActionNone {
		return
	}
	now := app.clock()
	elapsed := now.Sub(app.repeatStart).Milliseconds()
	if app.repeatInitial {
		if elapsed >= int64(cfg.Keys.RepeatDelayMs) {
			app.handleAction(Action{Type: app.repeatAction}, kb, app.inj, app.out())
			app.repeatLast = now
			app.repeatInitial = false
		}
	} else if now.Sub(app.repeatLast).Milliseconds() >= int64(cfg.Keys.RepeatRateMs) {
		app.handleAction(Action{Type: app.repeatAction}, kb, app.inj, app.out())
		app.repeatLast = now
	}
}

// checkCapsLock polls the Caps Lock light every capsEvery while shown.
// The first read after a show says only "on".
func (app *App) checkCapsLock() {
	if app.capsOn == nil || !app.visible {
		return
	}
	now := app.clock()
	if app.capsKnown && now.Sub(app.capsAt) < capsEvery {
		return
	}
	app.capsAt = now
	on := app.capsOn(now)
	first := !app.capsKnown
	if !first && on == app.kb.KeyboardLock {
		return
	}
	app.capsKnown = true
	app.kb.KeyboardLock = on
	Debugf("Keyboard Caps Lock %s", onOff(on))
	if first && !on {
		return
	}
	app.out().Notice("Keyboard Caps Lock "+capFirst(onOff(on)), now.Add(capsNoticeTime))
}

func (app *App) expireFlash() {
	app.expireTextFlash()
	app.expireKeyFlash()
}

// expireTextFlash ends the status bar flash and notice. It runs on the main thread and touches the renderer.
func (app *App) expireTextFlash() {
	rend := app.rend
	if app.shown && rend.flashText != "" && app.clock().After(rend.flashEnd) {
		rend.MarkDirty()
		rend.flashText = ""
	}
	if app.shown && rend.notice != "" && app.clock().After(rend.noticeEnd) {
		rend.MarkDirty()
		rend.notice = ""
	}
}

// expireKeyFlash ends a key flash. It runs on the input side and touches the keyboard state.
func (app *App) expireKeyFlash() {
	kb := app.kb
	if app.visible && kb.FlashCode != 0 && app.clock().After(kb.FlashUntil) {
		app.out().MarkDirty()
		kb.FlashCode = 0
	}
}

type padWaiter interface {
	Ready() (ch <-chan struct{}, ok bool)
}

// hiddenIdle is how often main pumps SDL events while hidden. Wakes come at once.
const hiddenIdle = 250 * time.Millisecond

// shownIdle is how often main pumps SDL events while shown with nothing to draw.
const shownIdle = 100 * time.Millisecond

// maxIdleWait is the longest input wait with no timer due.
const maxIdleWait = time.Second

// waitInput waits for a pad event, a wake or the next timer. A pad that can't report when it has events is polled.
func (app *App) waitInput() {
	var ready <-chan struct{}
	w, ok := app.pad.(padWaiter)
	if ok {
		ready, ok = w.Ready()
	}
	if !ok {
		if ms := app.pollMs(); ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		return
	}
	if app.pad.NeedsPolling() {
		ready = nil // polled every 4 ms: a pad sending 1000 reports a second must not wake each one
	}
	t := time.NewTimer(app.idleWait())
	defer t.Stop()
	select {
	case <-ready:
	case <-app.inputWake:
	case <-t.C:
	}
}

// idleWait is how long input may wait: until the next timer, at most maxIdleWait.
// A stick off center or a key repeat polls.
func (app *App) idleWait() time.Duration {
	if app.pad.NeedsPolling() || app.repeatAction != ActionNone {
		return time.Duration(app.pollMs()) * time.Millisecond
	}
	d := maxIdleWait
	until := func(left time.Duration) {
		if left <= 0 {
			left = 16 * time.Millisecond // due but still pending: poll as before, never spin
		}
		d = min(d, left)
	}
	kb, now := app.kb, app.clock() // time.Now when running, as the keyboard's timers
	if app.visible && kb.LongPressActive {
		lp := kb.HoldMs(app.config.Gamepad.LongPressMs, app.config.Gamepad.ModeHoldMs)
		until(kb.LongPressStart.Add(time.Duration(lp) * time.Millisecond).Sub(now))
		if holdFills(lp) {
			until(kb.NextHoldStep(lp).Sub(now))
		}
	}
	if app.visible && !app.closeAt.IsZero() && !app.closeTapOnly {
		until(app.modeHoldNext().Sub(now))
	}
	if kb.AltTabHeld {
		until(kb.AltTabLastTab.Add(3 * time.Second).Sub(now))
	}
	if app.visible && kb.FlashCode != 0 {
		until(kb.FlashUntil.Sub(now))
	}
	if app.visible && app.capsOn != nil {
		until(app.capsAt.Add(capsEvery).Sub(now))
	}
	if app.grabPending {
		until(app.grabPendingUntil.Sub(app.clock()))
	}
	if app.ungrabPending {
		until(app.ungrabUntil.Sub(app.clock()))
	}
	if app.pad.Fd() < 0 {
		until(app.reconnectLast.Add(2 * time.Second).Sub(app.clock()))
	}
	return d
}

// sleepMs is how long the loop sleeps after a pass. Vsync in Draw paces active rendering.
// Sleep when hidden, idle, or when the stick is active (sub-vsync polling).
func (app *App) sleepMs() int {
	if app.visible && app.rend.dirtyFrames > 0 && !app.pad.NeedsPolling() {
		return 0
	}
	return app.pollMs()
}

func (app *App) pollMs() int {
	polling := app.pad.NeedsPolling()
	pollMs := 16 // hidden idle: ~60Hz for IPC + gamepad checks
	if polling {
		pollMs = 4 // mouse/nav active: ~250Hz for smooth cursor
	}
	if app.repeatAction != ActionNone {
		var nextMs int64
		cfg, now := app.config, app.clock()
		if app.repeatInitial {
			nextMs = int64(cfg.Keys.RepeatDelayMs) - now.Sub(app.repeatStart).Milliseconds()
		} else {
			nextMs = int64(cfg.Keys.RepeatRateMs) - now.Sub(app.repeatLast).Milliseconds()
		}
		if nextMs > 0 && int(nextMs) < pollMs {
			pollMs = int(nextMs)
		}
	}
	return pollMs
}

// The three zones of the close button's hold, from the press: a release before
// holdHintAfter is a tap; after it, the hint shows and a release does nothing;
// at mode_hold_ms the mode switches.

// modeHold is mode_hold_ms
func (app *App) modeHold() time.Duration {
	return time.Duration(app.config.Gamepad.ModeHoldMs) * time.Millisecond
}

// checkModeHold shows the hint and fills its clock, and switches the mode
// when the hold runs out
func (app *App) checkModeHold() {
	kb, d, hold := app.kb, app.clock().Sub(app.closeAt), app.modeHold()
	if d >= hold {
		app.endModeHold()
		app.setMouseMode(!kb.MouseMode)
		return
	}
	show, fill := d >= modeHintAfter, 0
	if show {
		if !kb.ModeHold {
			app.out().Flash("") // a message would cover the hint
		}
		fill = min(holdSteps-1, int(d*holdSteps/hold))
	}
	if show != kb.ModeHold || fill != kb.ModeFill {
		kb.ModeHold, kb.ModeFill = show, fill
		app.out().MarkDirty()
	}
}

// modeHoldNext is when checkModeHold next has something to do
func (app *App) modeHoldNext() time.Time {
	if !app.kb.ModeHold {
		return app.closeAt.Add(modeHintAfter)
	}
	return app.closeAt.Add(time.Duration(app.kb.ModeFill+1) * app.modeHold() / holdSteps)
}

// endModeHold stops timing the close button and takes its hint down
func (app *App) endModeHold() {
	app.closeAt, app.closeTapOnly = time.Time{}, false
	if app.kb.ModeHold {
		app.kb.ModeHold, app.kb.ModeFill = false, 0
		app.out().MarkDirty()
	}
}

// setMouseMode switches between the keyboard and mouse mode. Held keys,
// modifiers and clicks are let go first, or a repeat would outlive the keys.
func (app *App) setMouseMode(on bool) {
	app.releaseHeld()
	app.kb.MouseMode = on
	app.out().MarkDirty()
	if on {
		Debugf("Mouse mode on")
		app.out().Flash("Mouse Mode")
	} else {
		Debugf("Mouse mode off")
		app.out().Flash("Keyboard")
	}
}

func (app *App) cycleTheme(step int) {
	app.themeIdx = (app.themeIdx + step + len(themeOrder)) % len(themeOrder)
	app.themePicked = true
	name := themeOrder[app.themeIdx]
	app.out().SetTheme(Themes[name])
	app.out().Later(func() { SaveTheme(name) })
}

func (app *App) changeSensitivity(step int) {
	s := min(50, max(1, app.config.Mouse.Sensitivity+step))
	app.config.Mouse.Sensitivity = s
	app.pad.SetSensitivity(s)
	app.out().Flash("Mouse Speed " + strconv.Itoa(s))
	app.out().Later(func() { SaveSensitivity(s) })
}
