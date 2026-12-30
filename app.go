package main //nolint:revive // main package needs no doc comment

import (
	"errors"
	"log"
	"net"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var themeOrder []string
var isWayland bool

// waylandLayerShell: compositor offers wlr-layer-shell (probed before SDL).
// layerShellMode: the window is a layer surface.
var waylandLayerShell, layerShellMode bool

func init() {
	for name := range Themes {
		themeOrder = append(themeOrder, name)
	}
	sort.Strings(themeOrder)
}

type App struct {
	config        Config
	running       atomic.Bool // set from the signal handler goroutine
	visible       bool
	daemon        bool
	togglePending bool
	showPending   bool   // IPC show: shown at the next pass unless held
	syncPending   bool   // the last hold ended: read the pad's state again
	padPath       string // the pad's device, for IPC info; under lock
	lock          sync.Mutex
	themeIdx      int
	themePicked   bool // the Theme key changed the theme
	posTop        bool // true = keyboard at top of screen
	window        *Window
	mon           MonitorRect // raw monitor bounds
	posArea       MonitorRect // positioning area (workarea on X11, same as mon on Wayland)
	winH          int32       // the window's height now: fullH, or stripH in mouse mode
	fullH, stripH int32
	winW          int32
	strip         bool  // the window is mouse mode's strip; main thread only
	winX          int32 // stored for re-apply after show
	winY          int32
	margin        int32

	repeatAction  ActionType // action to repeat (ActionNone = inactive)
	repeatStart   time.Time  // when key was first pressed
	repeatLast    time.Time  // when last repeat fired
	repeatInitial bool       // true = still in initial delay phase

	reconnectLast time.Time // cooldown for gamepad reconnection attempts

	closeAt      time.Time // the close button went down: timing the mode hold; zero when not
	closeTapOnly bool      // another button was down with it: no hint, no switch

	// the grab waits for held buttons to be released (see AnyButtonHeld); gives up after 500 ms
	grabPending      bool
	grabPendingUntil time.Time

	// after a hide the grab stays until the buttons are up, at most grabWait, so the game
	// does not get a toggle combo still held
	ungrabPending bool
	ungrabUntil   time.Time

	// IPC hold and restart (holds, holdWait under lock)
	holds      int                        // open hold connections: no show while > 0
	holdWait   []chan struct{}            // new holds waiting for the hide
	holders    map[chan struct{}]struct{} // answered holds, each woken to send a raiseLine
	restart    atomic.Bool                // Run returned for a restart: main runs the binary again
	startSpot  string                     // cursorSpot before the restart that started this run; "" is none
	restartErr error                      // why a restart cannot find the binary, set at start

	// the Theme key's hold opens the settings window: nil when the binary is not found
	settings      *settingsLaunch
	startSettings func(settingsLaunch) error // tests replace it

	layerClosedAt time.Time // last time the compositor closed the layer surface
	followedAt    time.Time // last check for a program started while shown

	// Caps Lock light of the physical keyboards (checkCapsLock)
	capsOn    func(now time.Time) bool // nil: not read
	capsAt    time.Time                // last read
	capsKnown bool                     // read since the last show

	// What the loop works on, set by Run (fakes in tests)
	kb   *KeyboardState
	inj  *Injector
	rend *Renderer
	pad  padDevice
	win  windowOps
	now  func() time.Time // nil: time.Now

	// Main thread: show time, first frame logged (noteShown)
	showFrom             time.Time
	showDone, showWarned bool

	// Input goroutine to main thread (runThreaded)
	ui         uiSink                        // nil: directUI
	jobs       jobQueue                      // window, renderer and file work for main
	frame      atomic.Pointer[KeyboardState] // latest copy for main to draw
	frameSeq   atomic.Uint64                 // bumped on each publish
	frameDirty bool                          // input side: publish at the end of the pass
	wake       chan struct{}                 // wakes main for a frame or a job
	inputWake  chan struct{}                 // wakes the input side for a toggle or the stop
	shown      bool                          // main's copy of visible, set by the show and hide jobs
}

func NewApp(config Config) *App {
	return &App{
		config:    config,
		visible:   true,
		wake:      make(chan struct{}, 1),
		inputWake: make(chan struct{}, 1),
	}
}

func (app *App) Run() error {
	// SDL needs all calls on one OS thread.
	runtime.LockOSThread()

	ValidateConfig(&app.config)
	cfg := app.config
	layout := layoutFor(cfg.Keys.Layout)
	theme := GetTheme(cfg.Theme.Name)

	setVideoDriver()

	// SDL turns the screensaver off by default, which on X11 blocks blanking,
	// DPMS and suspend. A keyboard has no use for that, so allow it before init.
	SDL3SetHint("SDL_VIDEO_ALLOW_SCREENSAVER", "1")

	if err := SDL3Init(SDL_INIT_VIDEO); err != nil {
		return err
	}
	defer SDL3Quit()

	initX11Detection()

	mon, monID := GetPrimaryMonitor()
	unit, pad, width, height := keyboardSize(layout, mon.W, cfg)
	// Fonts first, the legend height is measured in them
	fnt, err := openFonts(unit)
	if err != nil {
		return err
	}
	fontsOwned := false // the renderer closes them once it has them
	defer func() {
		if !fontsOwned {
			fnt.closeFonts()
		}
	}()
	legendRows, legendH := fnt.fitLegend(cfg, app.daemon, width, unit, pad)
	height += legendH
	if legendRows > 0 {
		Debugf("Legend: %d lines, %d px, icons %d%%", legendRows, legendH, fnt.legendIcons.iconPct)
	}
	Debugf("Monitor: %dx%d+%d+%d, scale=%d%%, unit=%d, window=%dx%d",
		mon.W, mon.H, mon.X, mon.Y, cfg.Keys.Scale, unit, width, height)

	wx, wy, ww, wh, waOk := GetWorkarea()
	posArea := placementArea(mon, MonitorRect{X: wx, Y: wy, W: ww, H: wh}, waOk, GetStrutInsets)

	x := posArea.X + (posArea.W-width)/2
	margin := int32(cfg.Window.Margin) //nolint:gosec // G115: margin fits in int32

	SaveFocusedWindow()

	// Set Wayland app_id so compositor rules can target this window
	SDL3SetHint("SDL_APP_ID", "gamepad-osk")
	if err := os.Setenv("SDL_APP_ID", "gamepad-osk"); err != nil {
		log.Printf("Warning: cannot set SDL_APP_ID: %v", err)
	}

	isWayland = SDL3GetCurrentVideoDriver() == "wayland"
	layerShellMode = isWayland && waylandLayerShell
	var window *Window
	switch {
	case layerShellMode:
		// Wayland: create roleless surface, attach layer-shell asynchronously
		setTargetDisplay(monID)
		window, err = createWaylandWindow("gamepad-osk", width, height)
		if err != nil {
			return err
		}
	case isWayland:
		// No layer-shell and no XWayland: a normal window, the compositor places it
		SDL3SetHint("SDL_WINDOW_ACTIVATE_WHEN_SHOWN", "0")
		window, err = SDL3CreateWindowWithProps("gamepad-osk", 0, 0, width, height,
			true, true, true, false)
		if err != nil {
			return err
		}
	default:
		// X11: override-redirect sets the stacking. SDL_WINDOW_ALWAYS_ON_TOP
		// sends _NET_WM_STATE_ABOVE to the root window, which makes xfwm4
		// re-check fullscreen and bring xfce4-panel back.
		window, err = SDL3CreateWindow("gamepad-osk",
			width, height,
			SDL_WINDOW_HIDDEN|SDL_WINDOW_BORDERLESS)
		if err != nil {
			return err
		}
		// Position set after app fields are initialized (computeY needs them)
	}
	defer func() {
		cleanupLayerShell()
		SDL3DestroyWindow(window)
	}()

	// Store for position toggling (must be set before computeY)
	app.window = window
	app.mon = mon
	app.posArea = posArea
	app.winH, app.fullH, app.winW = height, height, width
	app.winX = x
	app.margin = margin
	app.posTop = cfg.Window.Position == "top"
	app.winY = app.computeY()

	if !isWayland {
		SDL3SetWindowPosition(window, x, app.winY)
	}

	// Attach layer-shell asynchronously; configure arrives via the SDL event pump.
	// Skip in daemon mode (starts hidden, first toggle-show will attach).
	if layerShellMode && app.visible {
		attachLayerShellAsync(window, width, height, app.posTop, margin, cfg.Window.PanelAvoid)
	}

	renderer, err := SDL3CreateRenderer(window)
	if err != nil {
		return err
	}
	defer SDL3DestroyRenderer(renderer)
	SDL3SetRenderVSync(renderer, 1)
	SDL3SetRenderDrawBlendMode(renderer, 1) // SDL_BLENDMODE_BLEND
	Debugf("Renderer: %s", SDL3GetRendererName(renderer))

	// Set X11 hints AFTER renderer init (layer-shell handles this on Wayland)
	if !hasLayerShell() {
		SetNoFocusHints(window)
		// No RestoreFocus here: window is hidden, SDL init does not steal X11 focus when a WM is present
	}

	rend := NewRenderer(renderer, theme, unit, pad, fnt)
	fontsOwned = true
	defer rend.Destroy()
	rend.legendRows = legendRows
	app.stripH = stripHeight(pad, rend.statusH, fnt.legendLineH())
	Debugf("Mouse mode strip: %dx%d", width, app.stripH) // other tools read this line
	rend.keyShadow = cfg.Theme.KeyShadow
	rend.roundKeys = cfg.Theme.KeyStyle == "rounded"
	if rend.slowDraw = slowDrawSetting(os.Getenv("GAMEPAD_OSK_TEST_SLOW_DRAW_MS")); rend.slowDraw > 0 {
		log.Printf("Test setting: each frame takes %d ms more", rend.slowDraw.Milliseconds())
	}
	if rend.dump = os.Getenv("GAMEPAD_OSK_TEST_DUMP"); rend.dump != "" {
		log.Printf("Test setting: each frame is written to %s", rend.dump)
	}
	// Set opacity after renderer creation (SDL3 requires renderer to exist first)
	applyOpacity(window, rend, cfg.Window.Opacity)

	inj, err := NewInjector(cfg.Keys)
	if err != nil {
		log.Print(colorRed("Warning: key injection disabled: " + err.Error()))
		logPermissionFix()
		log.Printf("The on-screen keyboard will display but cannot send keystrokes.")
	}
	defer func() {
		if inj != nil {
			inj.Close()
		}
	}()

	gamepad := NewGamepadReader(cfg)
	if !gamepad.Open("") {
		log.Printf("Warning: no gamepad found")
		log.Printf("Usage: gamepad-osk --device /dev/input/gamepad0")
	}
	defer gamepad.Close()
	if cfg.Gamepad.Grab && app.visible {
		app.grabPending = true
		app.grabPendingUntil = time.Now().Add(500 * time.Millisecond)
	}

	ipc := NewIPCServer(func(cmd string, conn net.Conn) { app.ipcCommand(cmd, conn) })
	if err := ipc.Start(); err != nil {
		if errors.Is(err, errInstanceRunning) {
			// Lost a start race: two keyboards would fight over the pad
			return errors.New("another instance is already running")
		}
		log.Printf("Warning: IPC server failed: %v", err)
	}
	defer ipc.Stop()

	kb := NewKeyboardState(layout)
	kb.restoreCursor(app.startSpot)
	kb.now = app.clock
	// swap_xy may have been auto-detected at open
	padMarks(kb, gamepad.config, gamepad.Profile(), gamepad.Sticks(), app.daemon)
	if cut := legendCut(kb.Legend, width-2*pad, rend.legendMeasure(unit)); len(cut) > 0 {
		// Flip view and On/Off go first, a plain line only when more had to go
		logf := Debugf
		if slices.ContainsFunc(cut, func(t string) bool { return !slices.Contains(legendDropOrder, t) }) {
			logf = log.Printf
		}
		logf("Legend: no room for %s at this key size", strings.Join(cut, ", "))
	}
	app.kb, app.inj, app.rend, app.pad = kb, inj, rend, gamepad
	app.notePadPath()
	app.capsOn = capsSource(app.config)
	app.win = &sdlWindow{app: app, window: window, rend: rend, width: width}

	for i, name := range themeOrder {
		if name == cfg.Theme.Name {
			app.themeIdx = i
			break
		}
	}
	kb.OnThemeCycle = func() { app.cycleTheme(1) }
	kb.OnThemeCycleReverse = func() { app.cycleTheme(-1) }
	kb.OnSensitivityUp = func() { app.changeSensitivity(2) }
	kb.OnSensitivityDown = func() { app.changeSensitivity(-2) }
	kb.OnNotice = func(msg string) { app.out().Flash(msg) }

	app.running.Store(true)
	app.shown = app.visible

	// Show window after everything is initialized (avoids ghost frame)
	if app.visible {
		if !layerShellMode {
			rend.Draw(kb) // render first frame before showing (layer-shell: gated by IsLayerShellReady)
			SDL3ShowWindow(window)
			applyOpacity(window, rend, cfg.Window.Opacity) // re-apply after show
			if !isWayland {
				SDL3SetWindowPosition(window, x, app.winY)
				SetNoFocusHints(window)
			}
		}
		// Layer-shell: first frame comes after configure
	}

	app.runThreaded()
	return nil
}

func (app *App) handleAction(a Action, kb *KeyboardState, inj *Injector, rend screen) {
	if a.Type == ActionToggle {
		app.requestToggle()
		return
	}

	if !app.visible {
		return
	}

	// The desktop draws the cursor and the scrolled window, so neither needs a redraw
	if a.Type != ActionMouseMove && a.Type != ActionScroll {
		rend.MarkDirty()
	}

	switch a.Type { //nolint:exhaustive // ActionNone is filtered by caller

	case ActionNavigate:
		kb.ReleaseAltTab(inj)
		kb.Navigate(a.DX, a.DY)
		app.stopRepeat()
	case ActionPress:
		// A button released
		if kb.themeHoldLeft() {
			app.checkHold(app.config.Gamepad.ModeHoldMs) // read in the pass the hold ran out: it still counts
		}
		switch {
		case kb.SkipPress:
			// Accent popup was canceled while held: type nothing
			kb.SkipPress = false
		case app.repeatAction != ActionNone:
			// Was repeating: just stop, don't fire again
			app.stopRepeat()
		case kb.themeHoldLeft():
			// let go before the settings window: no tap, so the theme stays
		default:
			// Accent popup select, vowel short-press, or modifier: fire on release
			kb.PressCurrent(inj)
		}
		kb.CancelLongPress()
	case ActionPressStart:
		key := kb.CurrentKey()
		switch {
		case kb.HasHold(key):
			// Shift(LT)+hold on a vowel: accent popup. Super: a tap arms it
			// on release, a hold sends it alone.
			kb.StartLongPress()
		case !key.IsModifier && key.Label != themeKeyLabel && key.Label != "Paste" &&
			len(key.Combo) == 0 && key.ShiftCode == 0 && key.Label != "Esc":
			// Repeatable key: fire at once and start repeat
			once := kb.AltGrActive // used up by this press: a repeat would type another character
			kb.PressCurrent(inj)
			if once {
				kb.SkipPress = true // nor again on release
			} else {
				app.startRepeat(ActionPressRepeat)
			}
		}
		// Non-repeatable keys (shortcuts, Esc, Theme, Paste, modifiers) fire on release via ActionPress
	case ActionPressRepeat:
		kb.PressCurrent(inj)
	case ActionBackspace:
		if inj != nil {
			inj.PressKey(KEY_BACKSPACE, nil)
		}
		kb.FlashKey(KEY_BACKSPACE)
		app.startRepeat(ActionBackspace)
	case ActionBackspaceRelease:
		app.stopRepeat()
	case ActionSpace:
		if inj != nil {
			inj.PressKey(KEY_SPACE, nil)
		}
		kb.FlashKey(KEY_SPACE)
		app.startRepeat(ActionSpace)
	case ActionSpaceRelease:
		app.stopRepeat()
	case ActionEnter:
		if inj != nil {
			inj.PressKey(KEY_ENTER, nil)
		}
		kb.FlashKey(KEY_ENTER)
		app.startRepeat(ActionEnter)
	case ActionEnterRelease:
		app.stopRepeat()
	case ActionShiftOn:
		kb.ShiftActive = true
		kb.ShiftHeld = true
	case ActionShiftOff:
		kb.ShiftActive = false
		kb.ShiftHeld = false
	case ActionCapsToggle:
		kb.CapsActive = !kb.CapsActive
	case ActionMouseMove:
		if inj != nil {
			inj.MoveMouse(a.DX, a.DY)
		}
	case ActionLeftClick:
		if inj != nil {
			inj.ClickMouse(0x110, true) // BTN_LEFT press
		}
	case ActionLeftClickRelease:
		if inj != nil {
			inj.ClickMouse(0x110, false) // BTN_LEFT release
		}
	case ActionRightClick:
		if inj != nil {
			inj.ClickMouse(0x111, true) // BTN_RIGHT press
		}
	case ActionRightClickRelease:
		if inj != nil {
			inj.ClickMouse(0x111, false) // BTN_RIGHT release
		}
	case ActionPositionToggle:
		app.out().Later(app.togglePosition)
	case ActionScroll:
		if inj != nil {
			inj.Scroll(a.DX, a.DY)
		}
	case ActionArrow:
		app.arrow(kb, inj, a)
	case ActionMiddleClick, ActionMiddleClickRelease:
		if inj != nil {
			inj.ClickMouse(0x112, a.Type == ActionMiddleClick) // BTN_MIDDLE
		}
	case ActionBack:
		if inj != nil {
			code := uint16(0x113) // BTN_SIDE
			if kb.ShiftHeld {
				code = 0x114 // BTN_EXTRA: Shift turns back into forward
			}
			inj.ClickMouse(code, true)
		}
	case ActionBackRelease:
		if inj != nil { // both: Shift may have changed since the press
			inj.ClickMouse(0x113, false)
			inj.ClickMouse(0x114, false)
		}
	case ActionClose:
		app.closeButton(kb)
	case ActionCloseDown:
		if kb.AccentPopup != nil {
			// backs out of the popup on press, and the release is no tap
			kb.CancelAccentPopup()
			return
		}
		app.closeAt, app.closeTapOnly = app.clock(), a.NoHold
	case ActionCloseUp:
		// A release with no press seen, or after a cancel or a switch, is no tap.
		// One read in the pass the hold ran out still switches.
		d := app.clock().Sub(app.closeAt)
		timed, tapOnly := !app.closeAt.IsZero(), app.closeTapOnly
		app.endModeHold()
		switch {
		case timed && d < holdHintAfter && kb.MouseMode:
			app.setMouseMode(false) // back means the keyboard; the next tap closes
		case timed && d < holdHintAfter:
			app.closeButton(kb)
		case timed && !tapOnly && d >= app.modeHold():
			app.setMouseMode(!kb.MouseMode)
		}
	case ActionCloseCancel:
		app.endModeHold()
	}
}

// arrow is the d-pad in mouse mode: an arrow key, or with Shift held up and
// down change the pointer speed, as Shift+Up/Down do on the keyboard
func (app *App) arrow(kb *KeyboardState, inj *Injector, a Action) {
	if kb.ShiftHeld && a.DY != 0 {
		app.changeSensitivity(-2 * a.DY)
		return
	}
	code := map[[2]int]int{{0, -1}: KEY_UP, {0, 1}: KEY_DOWN, {-1, 0}: KEY_LEFT, {1, 0}: KEY_RIGHT}[[2]int{a.DX, a.DY}]
	if code != 0 && inj != nil {
		inj.PressKey(code, nil)
	}
}

// closeButton is a tap of the close button: it backs out of the accent popup,
// hides in daemon mode, or quits
func (app *App) closeButton(kb *KeyboardState) {
	if kb.AccentPopup != nil {
		kb.CancelAccentPopup()
		return
	}
	if app.daemon {
		app.requestToggle()
		return
	}
	app.stopRepeat()
	app.stop()
}

// placementArea is the part of the monitor the keyboard goes in. On X11 it is the
// workarea cut to the monitor. If that cuts nothing, panel struts are used,
// because XFCE gives one workarea for all monitors.
func placementArea(mon, wa MonitorRect, ok bool, struts func(MonitorRect) (top, bottom, left, right int32)) MonitorRect {
	if !ok || wa.W <= 0 || wa.H <= 0 {
		return mon
	}
	area := intersectRect(mon, wa)
	Debugf("Workarea: %dx%d+%d+%d, monitor: %dx%d+%d+%d, effective: %dx%d+%d+%d",
		wa.W, wa.H, wa.X, wa.Y, mon.W, mon.H, mon.X, mon.Y, area.W, area.H, area.X, area.Y)
	if area != mon {
		return area
	}
	top, bottom, left, right := struts(mon)
	if top <= 0 && bottom <= 0 && left <= 0 && right <= 0 {
		return area
	}
	area = MonitorRect{X: mon.X + left, Y: mon.Y + top, W: mon.W - left - right, H: mon.H - top - bottom}
	Debugf("Strut fallback: top=%d bottom=%d left=%d right=%d, effective: %dx%d+%d+%d",
		top, bottom, left, right, area.W, area.H, area.X, area.Y)
	return area
}

// The window and X11 calls of togglePosition and computeY are variables so tests can fake them.
var (
	fullscreenActive = IsFullscreenActive
	layerShellUp     = hasLayerShell
	moveLayer        = repositionLayerSurface
	moveWindow       = SDL3SetWindowPosition
)

// The strip's window calls, variables so tests can fake them
var (
	resizeWindow = SDL3SetWindowSize
	resizeLayer  = resizeLayerSurface
	clickThrough = func(w *Window, on bool) bool {
		if layerShellMode {
			return setLayerClickThrough(on)
		}
		return SetClickThrough(w, on)
	}
)

// stripHeight is the status bar and one legend line, padded as the keyboard is
func stripHeight(pad, statusH, lineH int32) int32 {
	return pad + statusH + lineH + pad
}

// setStrip shrinks the window to mouse mode's strip, at the same edge, or
// brings the keyboard back. Clicks pass through the strip. Run it on the main thread.
func (app *App) setStrip(on bool) {
	if on == app.strip {
		return
	}
	app.strip = on
	app.winH = app.fullH
	if on {
		app.winH = app.stripH
	}
	resizeWindow(app.window, app.winW, app.winH)
	if layerShellUp() {
		resizeLayer(app.winW, app.winH)
	} else if !isWayland {
		y := app.computeY()
		app.winY = y
		moveWindow(app.window, app.winX, y)
	}
	if !clickThrough(app.window, on) && on {
		logOnce("Mouse mode: clicks cannot pass through the strip on this desktop")
	}
	app.rend.MarkDirty()
}

// togglePosition moves the keyboard between top and bottom and saves it. Run it on the main thread.
func (app *App) togglePosition() {
	app.posTop = !app.posTop
	if app.posTop {
		app.rend.Flash("↑ TOP")
	} else {
		app.rend.Flash("↓ BOTTOM")
	}
	if layerShellUp() {
		moveLayer(app.posTop, app.margin, app.window)
	} else {
		app.winY = app.computeY()
		moveWindow(app.window, app.winX, app.winY)
	}
	SavePosition(app.posTop)
}

// computeY returns the window Y position based on current fullscreen state.
// When a fullscreen window is active, uses raw monitor bounds (screen edge).
// Otherwise uses workarea bounds (respects panels/taskbars).
func (app *App) computeY() int32 {
	area := app.posArea
	if fullscreenActive() {
		area = app.mon
	}
	if app.posTop {
		return area.Y + app.margin
	}
	return area.Y + area.H - app.winH - app.margin
}

func (app *App) startRepeat(action ActionType) {
	// Don't restart repeat if already repeating this action (called from repeat loop)
	if app.repeatAction == action {
		return
	}
	app.repeatAction = action
	app.repeatStart = app.clock()
	app.repeatInitial = true
}

// releasePadHolds lets go of what a held pad button or trigger kept down, for a pad that
// disconnects mid-hold. Toggled keys (Caps, sticky modifiers, Alt-Tab) stay.
func (app *App) releasePadHolds(kb *KeyboardState, inj *Injector) {
	app.stopRepeat()
	if kb.ShiftHeld {
		kb.ShiftHeld = false
		kb.ShiftActive = false
	}
	kb.CloseAccentPopup()
	kb.SkipPress = false
	releaseMouseButtons(inj)
}

// releaseMouseButtons lets go of every mouse button the pad can hold down
func releaseMouseButtons(inj *Injector) {
	if inj == nil {
		return
	}
	for b := uint16(0x110); b <= 0x114; b++ { // BTN_LEFT, RIGHT, MIDDLE, SIDE, EXTRA
		inj.ClickMouse(b, false)
	}
}

func (app *App) stopRepeat() {
	app.repeatAction = ActionNone
}

// slowDrawSetting reads the slow-frame test setting in ms. Anything else is off.
func slowDrawSetting(v string) time.Duration {
	ms, err := strconv.Atoi(v)
	if err != nil || ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

type opacityPath int

const (
	opacityOpaque  opacityPath = iota // opacity 1: nothing to do
	opacityWindow                     // SDL window opacity: X11, Wayland without layer-shell
	opacitySurface                    // compositor alpha modifier on the layer surface
	opacityLayer                      // layer surface without alpha modifier: renderer draws see-through
)

// chooseOpacityPath picks the opacity method. Layer-shell attaches on each show (daemon starts hidden),
// so decide after every attach. Window opacity has no effect on a layer surface.
func chooseOpacityPath(opacity float64, layerShell, alphaModifier bool) opacityPath {
	switch {
	case opacity >= 1:
		return opacityOpaque
	case !layerShell:
		return opacityWindow
	case alphaModifier:
		return opacitySurface
	default:
		return opacityLayer
	}
}

// applyOpacity sets the opacity by the method that works on the current window. Call it after each show.
func applyOpacity(window *Window, rend *Renderer, opacity float64) {
	path := chooseOpacityPath(opacity, hasLayerShell(), hasAlphaModifier())
	rend.layerOpacity = 1
	switch path {
	case opacityWindow:
		SDL3SetWindowOpacity(window, float32(opacity))
	case opacitySurface:
		setLayerOpacity(opacity)
		Debugf("Opacity %.2f via compositor alpha modifier", opacity)
	case opacityLayer:
		rend.layerOpacity = opacity
		rend.MarkDirty()
		Debugf("Opacity %.2f drawn by the renderer: compositor has no alpha modifier", opacity)
	case opacityOpaque:
	}
}

// setVideoDriver prefers native Wayland over XWayland in a Wayland session,
// unless the compositor lacks layer-shell (GNOME). There a Wayland window
// can't place itself, stay on top or refuse focus. An XWayland
// override-redirect one can. Call before SDL starts.
func setVideoDriver() {
	if os.Getenv("WAYLAND_DISPLAY") == "" || os.Getenv("SDL_VIDEODRIVER") != "" {
		return
	}
	layerShell := probeLayerShell()
	driver := chooseVideoDriver(layerShell, os.Getenv("DISPLAY") != "")
	switch {
	case layerShell == 0 && driver == "x11":
		log.Printf("Compositor has no wlr-layer-shell (GNOME?), using XWayland for the overlay")
	case layerShell == 0:
		log.Printf("Warning: compositor has no wlr-layer-shell and XWayland is not available, using a normal window")
	}
	if err := os.Setenv("SDL_VIDEODRIVER", driver); err != nil {
		log.Printf("Warning: cannot set SDL_VIDEODRIVER: %v", err)
	}
	waylandLayerShell = layerShell == 1
}

// chooseVideoDriver picks SDL's video driver in Wayland from the layer-shell probe
// (1 yes, 0 no, -1 failed) and whether XWayland is there.
func chooseVideoDriver(layerShell int, hasXWayland bool) string {
	if layerShell == 0 && hasXWayland {
		return "x11"
	}
	return "wayland"
}
