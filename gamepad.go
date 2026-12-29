package main

import (
	"encoding/binary"
	"log"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//nolint:revive // Match Linux evdev naming
const (
	evdevEV_KEY = 0x01
	evdevEV_ABS = 0x03
	evdevEV_SYN = 0x00
	synDropped  = 0x03 // synReport (0x00) is in injector.go
	// EVIOCGKEY(96): the pressed-key bitmap, KEY_MAX 0x2ff = 768 bits
	eviocgkey96 = 0x80604518
	// EVIOCGBIT(EV_KEY, 96): the buttons a device has
	eviocgbitKey96 = 0x80604521

	// Standard evdev button codes
	BTN_SOUTH      = 0x130 // 304: Xbox A, PS Cross
	BTN_EAST       = 0x131 // 305: Xbox B, PS Circle
	BTN_NORTH      = 0x133 // 307: Xbox Y/X (varies!)
	BTN_WEST       = 0x134 // 308: Xbox X/Y (varies!)
	BTN_TL         = 0x136 // 310: LB/L1
	BTN_TR         = 0x137 // 311: RB/R1
	BTN_TL2        = 0x138 // 312: LT/L2 (digital, Switch Pro)
	BTN_TR2        = 0x139 // 313: RT/R2 (digital, Switch Pro)
	BTN_THUMBL     = 0x13d // 317: L3
	BTN_THUMBR     = 0x13e // 318: R3
	BTN_DPAD_UP    = 0x220 // 544: DS3 D-pad (button, not axis)
	BTN_DPAD_DOWN  = 0x221 // 545
	BTN_DPAD_LEFT  = 0x222 // 546
	BTN_DPAD_RIGHT = 0x223 // 547

	ABS_X     = 0x00
	ABS_Y     = 0x01
	ABS_Z     = 0x02 // LT
	ABS_RX    = 0x03
	ABS_RY    = 0x04
	ABS_RZ    = 0x05 // RT
	ABS_HAT0X = 0x10
	ABS_HAT0Y = 0x11

	absNone = 0xffff // no axis: never matches an evdev ABS code (max 0x3f)

	EVIOCGRAB = 0x40044590

	// EVIOCGABS(axis) = _IOR('E', 0x40 + axis, struct input_absinfo)
	// input_absinfo is 6 x int32 = 24 bytes, so _IOR size = 24
	// _IOR('E', 0x40+axis, 24) = 0x80184540 + axis
	eviocgabsBase = 0x80184540
)

// axisRange stores min/max for a single evdev axis.
type axisRange struct {
	min, max int32
}

type ActionType int

const (
	ActionNone ActionType = iota
	ActionNavigate
	ActionPress
	ActionPressStart
	ActionBackspace
	ActionSpace
	ActionEnter
	ActionShiftOn
	ActionShiftOff
	ActionCapsToggle
	ActionClose
	ActionMouseMove
	ActionLeftClick
	ActionLeftClickRelease
	ActionRightClick
	ActionRightClickRelease
	ActionPositionToggle
	ActionPressRepeat
	ActionBackspaceRelease
	ActionSpaceRelease
	ActionEnterRelease
	ActionToggle
	ActionButton // raw mode: a face, shoulder or menu button, by code
	// With the mouse on, the close button acts on release: a tap closes, a hold
	// switches between the keyboard and mouse mode (the app times it)
	ActionCloseDown
	ActionCloseUp
	ActionCloseCancel // another button or trigger went down during the hold
	// Mouse mode
	ActionScroll // the wheel: DX right, DY up, in notches
	ActionArrow  // the d-pad: an arrow key, DX or DY
	ActionBack
	ActionBackRelease
	ActionMiddleClick
	ActionMiddleClickRelease
)

type Action struct {
	Type    ActionType
	DX      int
	DY      int
	Code    uint16 // ActionButton: the evdev code
	Pressed bool   // ActionButton: down or up
	Repeat  bool   // ActionNavigate: from holding the direction, not a new push
	NoHold  bool   // ActionCloseDown: another button was down already: a tap only
}

type NavAxis struct {
	Direction int
	HeldSince time.Time
	LastMove  time.Time
	Tilt      float64 // stick only: past the deadzone, 0..1
}

// stickTilt is the deflection past the deadzone, 0 to 1
func stickTilt(m, dz float64) float64 {
	if dz >= 1 {
		return 0
	}
	return math.Min(1, math.Max(0, (m-dz)/(1-dz)))
}

// mouseCurve shapes the mouse deflection: 0 is linear, higher blends in a cubic ramp
func mouseCurve(m, dz float64, curve int) float64 {
	c := math.Min(1, math.Max(0, float64(curve)/100))
	t := stickTilt(m, dz)
	return (1-c)*m + c*t*t*t
}

// navInterval is the nav repeat interval, slowed by a small stick tilt
func (gp *GamepadReader) navInterval(n *NavAxis, stick bool) time.Duration {
	interval := n.RepeatInterval()
	if stick {
		interval = time.Duration(float64(interval) / navCurveFactor(n.Tilt, gp.config.Gamepad.NavCurve))
	}
	return interval
}

// navCurveFactor is 1 at full tilt, down to 0.2 for a small tilt
func navCurveFactor(tilt float64, curve int) float64 {
	c := math.Min(1, math.Max(0, float64(curve)/100))
	return math.Max(0.2, (1-c)+c*tilt*tilt)
}

func (n *NavAxis) RepeatInterval() time.Duration {
	if n.HeldSince.IsZero() {
		return 300 * time.Millisecond
	}
	elapsed := time.Since(n.HeldSince).Seconds()
	t := math.Min(elapsed/1.0, 1.0)
	ms := 300.0 + (80.0-300.0)*t
	return time.Duration(ms) * time.Millisecond
}

type GamepadReader struct {
	config     Config
	fd         *os.File
	path       string    // the device opened
	keyCaps    [96]byte  // the buttons the device has
	rawButtons bool      // settings window: buttons come out as ActionButton, no action map
	watch      *padWatch // wakes the input side
	grabbed    bool
	navX       NavAxis
	navY       NavAxis
	navRawX    float64 // the nav stick as read
	navRawY    float64
	pendingNav []Action // a second move from one nav event, for feed to collect
	dpadX      NavAxis
	dpadY      NavAxis
	mouseX     float64 // the stick, 0 while it rests inside the deadzone
	mouseRemX  float64 // pixel fractions carried to the next pass
	mouseRemY  float64
	mouseY     float64
	mouseRawX  float64 // the stick as read
	mouseRawY  float64
	mouseLast  time.Time            // last pass that moved the pointer, zero when the stick is centered
	clock      func() time.Time     // time.Now; tests set it
	ltActive   bool                 // shift axis held
	trigActive map[uint16]bool      // other trigger axes held, per axis
	axisRanges map[uint16]axisRange // per-axis min/max from EVIOCGABS
	actionMap  ActionMap            // keyMap or modeMap, by mouseMode
	keyMap     ActionMap
	modeMap    ActionMap
	mouseMode  bool    // buttons take the mouse-mode table; the nav stick is the wheel
	wheelRemX  float64 // notch fractions carried to the next pass
	wheelRemY  float64
	wheelLast  time.Time // last pass that turned the wheel, zero when the stick is centered
	wheelNotch time.Time // last notch turned: a push this soon after it gets no instant notch
	pressBtn   uint16    // "press" button evdev code
	shiftAxis  uint16    // "shift" axis for hold behavior
	// Configurable stick axis codes
	navAxisX   uint16
	navAxisY   uint16
	mouseAxisX uint16
	mouseAxisY uint16
	deviceName string // currently unused; stored for future logging/diagnostics
	profile    string // controller profile ID, detected on every Open unless set in config
	// What auto would pick on this pad, whatever the config says: the settings
	// window previews a config that may change those settings to auto
	detected               string
	autoSwapXY, autoSwapAB bool

	// swap_xy and swap_ab as configured (auto, true, false).
	// config.Gamepad holds the values in effect, decided again on every Open.
	swapXYSetting, swapABSetting string

	// DInput/HID-generic layout (e.g. 8BitDo over Bluetooth): right stick on
	// ABS_Z/ABS_RZ, no ABS_RX/ABS_RY, triggers digital (BTN_TL2/BTN_TR2).
	hasAxis      map[uint16]bool
	axesKnown    bool // hasAxis is from an open pad
	dinputLayout bool

	// Toggle combo state
	comboButtons    []ComboButton         // parsed from config at startup (nil = disabled)
	comboPeriodMs   int                   // timing window
	btnHeld         map[uint16]bool       // current button press state
	clickDown       map[uint16]ActionType // buttons and triggers holding a click down since the last mode switch
	modeDown        map[uint16]bool       // buttons that went down in mouse mode: on the keyboard their release only lets go
	axisState       map[uint16]int32      // current axis values (for d-pad and triggers)
	comboFirstPress time.Time             // when the first combo button was pressed
	comboFired      bool                  // edge-trigger flag (prevents repeat while held)
	comboSwallow    map[uint16]bool       // combo buttons held when it fired: their release does nothing

	// The close button's hold: another button or trigger down cancels it, once per hold
	closeCancelled bool
	cancelPending  bool // feed sends ActionCloseCancel after the event's own action

	// Last Open() error string. Suppresses repeat log lines while the
	// reconnect loop retries every 2s with the same error (e.g. no gamepad
	// plugged in). Cleared on successful open.
	lastOpenErr string
	dropped     bool // SYN_DROPPED seen: skip events until the next SYN_REPORT
}

// mouseStep is the time of one sensitivity step. A pass after a stall
// moves at most maxMouseSteps.
const (
	mouseStep     = time.Second / 60
	maxMouseSteps = 4.0
)

func NewGamepadReader(config Config) *GamepadReader {
	gp := &GamepadReader{
		config: config,
		axisRanges: map[uint16]axisRange{
			// Defaults for Xbox 360/One (overridden by readAxisInfo if available)
			ABS_X:  {-32768, 32767},
			ABS_Y:  {-32768, 32767},
			ABS_RX: {-32768, 32767},
			ABS_RY: {-32768, 32767},
			ABS_Z:  {0, 255},
			ABS_RZ: {0, 255},
		},
		btnHeld:      make(map[uint16]bool),
		modeDown:     make(map[uint16]bool),
		clickDown:    make(map[uint16]ActionType),
		axisState:    make(map[uint16]int32),
		trigActive:   make(map[uint16]bool),
		hasAxis:      make(map[uint16]bool),
		comboSwallow: make(map[uint16]bool),

		swapXYSetting: config.Gamepad.SwapXY,
		swapABSetting: config.Gamepad.SwapAB,
		clock:         time.Now,
		watch:         newPadWatch(),
	}

	gp.setStickAxes()
	if gp.initCombo() && gp.comboButtons != nil {
		log.Printf("Toggle combo: %s (%dms window)", config.Gamepad.ToggleCombo, gp.comboPeriodMs)
	}

	return gp
}

// initCombo parses toggle_combo with the driver fixes applied.
// It returns false if the combo is invalid.
func (gp *GamepadReader) initCombo() bool {
	gp.comboButtons = nil
	if gp.config.Gamepad.ToggleCombo == "" {
		return true
	}
	buttons, err := parseComboSwap(gp.config.Gamepad.ToggleCombo, isSwapXY(gp.config.Gamepad), isSwapAB(gp.config.Gamepad))
	if err != nil {
		log.Printf("Warning: invalid toggle_combo: %v", err)
		return false
	}
	gp.comboButtons = buttons
	gp.comboPeriodMs = gp.config.Gamepad.ComboPeriodMs
	if gp.comboPeriodMs <= 0 {
		gp.comboPeriodMs = 200
	}
	return true
}

// setStickAxes configures stick assignments (mouse_stick sets mouse, other
// stick = nav). On DInput-layout pads the right stick lives on ABS_Z/ABS_RZ.
func (gp *GamepadReader) setStickAxes() {
	rx, ry := uint16(ABS_RX), uint16(ABS_RY)
	if gp.dinputLayout {
		rx, ry = ABS_Z, ABS_RZ
	}
	if gp.config.Gamepad.MouseStick == "left" {
		gp.mouseAxisX, gp.mouseAxisY = ABS_X, ABS_Y
		gp.navAxisX, gp.navAxisY = rx, ry
	} else {
		gp.mouseAxisX, gp.mouseAxisY = rx, ry
		gp.navAxisX, gp.navAxisY = ABS_X, ABS_Y
	}
}

// detectLayout checks for a DInput/HID-generic axis layout: ABS_Z/ABS_RZ
// present but no ABS_RX/ABS_RY means Z/RZ are the right stick, not triggers.
func (gp *GamepadReader) detectLayout() {
	gp.dinputLayout = !gp.hasAxis[ABS_RX] && !gp.hasAxis[ABS_RY] &&
		gp.hasAxis[ABS_Z] && gp.hasAxis[ABS_RZ]
	if gp.dinputLayout {
		log.Printf("Detected DInput axis layout: right stick on ABS_Z/ABS_RZ, digital triggers")
	}
	gp.setStickAxes()
}

// initButtonMap builds the action map and finds special button codes.
// Called after device open so swap_xy auto-detect can take effect.
func (gp *GamepadReader) initButtonMap() {
	gp.keyMap = BuildActionMap(gp.config.Gamepad, gp.config.Mouse.Enabled)
	gp.modeMap = BuildMouseModeMap(gp.config.Gamepad)
	table := padTable(gp.config.Gamepad)

	gp.pressBtn = BTN_SOUTH
	if info, ok := table[gp.config.Gamepad.Buttons.Press]; ok {
		gp.pressBtn = info.EvdevBtn
	}
	// Only an axis-mapped shift gets hold-on-axis handling. A button-mapped
	// shift is released through BtnRelease (see BuildActionMap).
	gp.shiftAxis = absNone
	if info, ok := table[gp.config.Gamepad.Buttons.Shift]; ok && info.IsAxis {
		gp.shiftAxis = info.EvdevAxis
	}
	for _, m := range []*ActionMap{&gp.keyMap, &gp.modeMap} {
		gp.fixMap(m)
	}
	if gp.rawButtons {
		gp.pressBtn = absNone
	}
	if gp.dinputLayout {
		gp.shiftAxis = absNone
	} else {
		for _, t := range []struct{ axis, btn uint16 }{{ABS_Z, BTN_TL2}, {ABS_RZ, BTN_TR2}} {
			if gp.hasAxis[t.axis] && gp.pressBtn == t.btn {
				gp.pressBtn = absNone
			}
		}
	}
	gp.actionMap = gp.keyMap
	if gp.mouseMode {
		gp.actionMap = gp.modeMap
	}
}

// fixMap fits an action map to the open pad: raw mode, the DInput layout and
// triggers sent twice
func (gp *GamepadReader) fixMap(m *ActionMap) {
	if gp.rawButtons {
		// every button comes out raw; the triggers do nothing
		clear(m.AxisActions)
		clear(m.AxisRelease)
	}
	if gp.dinputLayout {
		// Z/RZ are the right stick here: drop trigger-axis actions, the
		// digital BTN_TL2/BTN_TR2 mappings (dual-mapped) remain active.
		for _, ax := range []uint16{ABS_Z, ABS_RZ} {
			delete(m.AxisActions, ax)
			delete(m.AxisRelease, ax)
		}
		return
	}
	// DS3, DS4 and DualSense send triggers as axis and button. Use the
	// axis alone, or every action fires twice.
	for _, t := range []struct{ axis, btn uint16 }{{ABS_Z, BTN_TL2}, {ABS_RZ, BTN_TR2}} {
		if gp.hasAxis[t.axis] {
			delete(m.BtnPress, t.btn)
			delete(m.BtnRelease, t.btn)
		}
	}
}

// SetMouseMode switches the button table and the nav stick between the
// keyboard and mouse mode. A held stick or d-pad starts again from rest.
func (gp *GamepadReader) SetMouseMode(on bool) {
	if on != gp.mouseMode {
		gp.switchMode(on, gp.readAxes())
	}
}

// switchMode is SetMouseMode with the sticks as read now (abs)
func (gp *GamepadReader) switchMode(on bool, abs map[uint16]int32) {
	gp.mouseMode = on
	clear(gp.clickDown) // the switch let go of every click
	gp.actionMap = gp.keyMap
	if on {
		gp.actionMap = gp.modeMap
	}
	gp.navX, gp.navY, gp.dpadX, gp.dpadY = NavAxis{}, NavAxis{}, NavAxis{}, NavAxis{}
	gp.navRawX, gp.navRawY = 0, 0
	gp.wheelRemX, gp.wheelRemY, gp.wheelLast = 0, 0, time.Time{}
	// A stick held still sends no events: read it now. Held into mouse mode,
	// it scrolls at the timed rate, with no instant notch.
	gp.syncNav(abs)
	gp.pendingNav = nil
	gp.wheelNotch = gp.clock()
}

func (gp *GamepadReader) Open(devicePath string) bool {
	path := devicePath
	if path == "" {
		path = gp.config.Gamepad.Device
	}
	if path == "" {
		path = gp.autoDetect()
	}
	if path == "" {
		return false
	}

	// O_NONBLOCK at open, not set later: Fd() then leaves the fd non-blocking,
	// so a read on an idle pad can't block the input side.
	fd, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // G304: path is from config or /dev/input
	if err != nil {
		errStr := err.Error()
		if errStr != gp.lastOpenErr {
			gp.lastOpenErr = errStr
			if os.IsPermission(err) {
				log.Print(colorRed("Error: cannot read " + path + ": permission denied"))
				logPermissionFix()
			} else {
				log.Printf("Error opening %s: %v", path, err)
			}
		} else {
			Debugf("Error opening %s: %v (repeat suppressed)", path, err)
		}
		return false
	}
	gp.lastOpenErr = ""
	gp.fd = fd
	gp.path = path
	gp.readKeyCaps()
	gp.watch.start(fd)
	gp.readAxisInfo()
	gp.detectLayout()
	if st := gp.Sticks(); st != bothSticks {
		log.Printf("Pad sticks: left %v, right %v: the legend leaves out the missing ones", st.left, st.right)
	}
	// xpad, xpadneo and xone report the physical X as BTN_X (= BTN_NORTH), at
	// the west position. SDL corrects this in userspace; raw evdev readers
	// must swap. Resolve symlinks first: sysfs and /proc index by eventNN.
	resolvedPath := path
	if rp, err := filepath.EvalSymlinks(path); err == nil {
		resolvedPath = rp
	}
	gp.applyDevice(readDeviceInfo(resolvedPath))

	if gp.rawButtons {
		keys, ok := gp.readKeyState()
		if !ok {
			keys = [96]byte{}
		}
		gp.openSyncFrom(keys[:], gp.readAxes())
	}
	log.Printf("Opened gamepad: %s", path)
	return true
}

// readKeyCaps reads which buttons the device has
func (gp *GamepadReader) readKeyCaps() {
	gp.keyCaps = [96]byte{}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(), eviocgbitKey96,
		uintptr(unsafe.Pointer(&gp.keyCaps[0]))) //nolint:gosec // G103: ioctl requires pointer to kernel struct
	if errno != 0 {
		Debugf("Gamepad button list not readable (%v)", errno)
	}
}

// HasButton says whether the open pad has the button at a config name's
// place (a, b, x, y, ...), after swap_ab and swap_xy
func (gp *GamepadReader) HasButton(name string) bool {
	info, ok := padTable(gp.config.Gamepad)[name]
	if !ok || gp.fd == nil {
		return false
	}
	c := info.EvdevBtn
	return int(c/8) < len(gp.keyCaps) && gp.keyCaps[c/8]&(1<<(c%8)) != 0
}

// Path is the device the reader opened, "" when none
func (gp *GamepadReader) Path() string {
	if gp.fd == nil {
		return ""
	}
	return gp.path
}

// readKeyState reads which buttons are down now
func (gp *GamepadReader) readKeyState() ([96]byte, bool) {
	var keys [96]byte
	if gp.fd == nil {
		return keys, false
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(), eviocgkey96,
		uintptr(unsafe.Pointer(&keys[0]))) //nolint:gosec // G103: ioctl requires pointer to kernel struct
	return keys, errno == 0
}

// readAxes reads every stick, trigger and hat value now
func (gp *GamepadReader) readAxes() map[uint16]int32 {
	abs := make(map[uint16]int32)
	if gp.fd == nil {
		return abs
	}
	for _, axis := range []uint16{ABS_X, ABS_Y, ABS_RX, ABS_RY, ABS_Z, ABS_RZ, ABS_HAT0X, ABS_HAT0Y} {
		var info [6]int32
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(),
			uintptr(eviocgabsBase+uint32(axis)), //nolint:gosec // G115: axis fits in uint32
			uintptr(unsafe.Pointer(&info[0])))   //nolint:gosec // G103: ioctl requires pointer to kernel struct
		if errno == 0 {
			abs[axis] = info[0]
		}
	}
	return abs
}

// SyncQuiet reads the pad's state again and takes it as is: buttons held
// or up, sticks and d-pad where they are, and fires nothing. For a pad
// another reader had grabbed (the settings window) while events went past.
func (gp *GamepadReader) SyncQuiet() {
	keys, ok := gp.readKeyState()
	if !ok {
		keys = [96]byte{}
	}
	gp.syncQuietFrom(keys[:], gp.readAxes())
}

// openSyncFrom is the settings window's read at open: a button held while
// the window opens counts as held, but a d-pad held does not move the focus
// until pressed again (a held stick sends events all the time, so it
// navigates at its next event)
func (gp *GamepadReader) openSyncFrom(keys []byte, abs map[uint16]int32) {
	gp.syncQuietFrom(keys, abs)
	gp.navX, gp.navY, gp.dpadX, gp.dpadY = NavAxis{}, NavAxis{}, NavAxis{}, NavAxis{}
}

func (gp *GamepadReader) syncQuietFrom(keys []byte, abs map[uint16]int32) {
	down := func(c uint16) bool { return int(c/8) < len(keys) && keys[c/8]&(1<<(c%8)) != 0 }
	for code := range gp.btnHeld {
		gp.btnHeld[code] = down(code)
	}
	for code := uint16(0x120); code <= 0x13f; code++ {
		if down(code) {
			gp.btnHeld[code] = true
		}
	}
	gp.navX, gp.navY, gp.dpadX, gp.dpadY = NavAxis{}, NavAxis{}, NavAxis{}, NavAxis{}
	gp.navRawX, gp.navRawY = 0, 0
	gp.mouseRawX, gp.mouseRawY, gp.mouseX, gp.mouseY = 0, 0, 0, 0
	gp.ltActive = false
	clear(gp.trigActive)
	clear(gp.comboSwallow)
	gp.comboFired = false
	for axis, v := range abs {
		if axis != gp.navAxisX && axis != gp.navAxisY {
			gp.handleAxis(axis, v)
		}
	}
	gp.syncNav(abs)
	gp.pendingNav = nil
	for _, d := range []struct {
		code uint16
		nav  *NavAxis
		dir  int
		isX  bool
		name string
	}{{BTN_DPAD_UP, &gp.dpadY, -1, false, "D-pad Y"}, {BTN_DPAD_DOWN, &gp.dpadY, 1, false, "D-pad Y"},
		{BTN_DPAD_LEFT, &gp.dpadX, -1, true, "D-pad X"}, {BTN_DPAD_RIGHT, &gp.dpadX, 1, true, "D-pad X"}} {
		if down(d.code) {
			gp.btnHeld[d.code] = true
			gp.updateNav(d.nav, d.dir, d.isX, d.name)
		}
	}
	// A button down now was pressed out of sight: its release does nothing
	// either (held Type would type on release). A trigger held through it
	// stays down without a ShiftOn: the keyboard shows unshifted until it is
	// pulled again; its release sends a harmless ShiftOff.
	for code, held := range gp.btnHeld {
		if held {
			gp.comboSwallow[code] = true
		}
	}
	gp.cancelPending = false // it fires nothing
}

// applyDevice sets up what depends on the open pad: swap fixes, profile,
// button map and combo. Every Open starts from the configured values.
func (gp *GamepadReader) applyDevice(info deviceInfo) {
	gp.deviceName = info.Name
	gp.config.Gamepad.SwapXY = gp.swapXYSetting
	gp.autoSwapXY = isXpadDriver(info.Driver) || isXboxName(info.Name)
	gp.autoSwapAB = reportsABByLabel(info)
	gp.detected = detectProfile(info)
	if gp.swapXYSetting == "auto" || gp.swapXYSetting == "" {
		switch {
		case isXpadDriver(info.Driver):
			log.Printf("Auto-detected xpad driver, enabling swap_xy")
			gp.config.Gamepad.SwapXY = "true"
		case isXboxName(info.Name):
			// Fallback for uinput-created virtual gamepads (Steam, Sunshine)
			// that have no sysfs driver link
			log.Printf("Auto-detected Xbox pad by name, enabling swap_xy")
			gp.config.Gamepad.SwapXY = "true"
		default:
			Debugf("swap_xy auto: off for %q (driver %q)", info.Name, info.Driver)
		}
	}

	gp.config.Gamepad.SwapAB = gp.swapABSetting
	if gp.swapABSetting == "auto" || gp.swapABSetting == "" {
		if reportsABByLabel(info) {
			log.Printf("Auto-detected Switch 2 Pro on hid-nintendo, enabling swap_ab")
			gp.config.Gamepad.SwapAB = "true"
		}
	}

	gp.profile = gp.config.Gamepad.Controller
	if gp.profile == "" || gp.profile == ProfileAuto {
		gp.profile = gp.detected
		log.Printf("Controller profile: %s (detected)", ControllerProfiles[gp.profile].Name)
	}

	gp.initButtonMap()
	gp.initCombo()
}

type deviceInfo struct {
	Name    string
	Driver  string // kernel driver of the parent device, empty for uinput pads
	Vendor  string // USB vendor ID, lower-case hex
	Product string // USB product ID, lower-case hex
}

// readDeviceInfo reads the sysfs info of an evdev node, empty if missing
func readDeviceInfo(devPath string) deviceInfo {
	base := filepath.Join("/sys/class/input", filepath.Base(devPath), "device")
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(base, p)) //nolint:gosec // G304: sysfs path built from device name
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	info := deviceInfo{
		Name:    read("name"),
		Vendor:  strings.ToLower(read("id/vendor")),
		Product: strings.ToLower(read("id/product")),
	}
	if link, err := os.Readlink(filepath.Join(base, "device", "driver")); err == nil {
		info.Driver = filepath.Base(link)
	}
	return info
}

// xpad, xpadneo and xone emit BTN_X (= BTN_NORTH) for the physical X
// button at the WEST position.
func isXpadDriver(driver string) bool {
	return driver == "xpad" || driver == "xpadneo" || driver == "xone"
}

// isXboxName matches Xbox pads by name, for uinput pads without a driver.
func isXboxName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "x-box") || strings.Contains(n, "xbox")
}

// Profile returns the open pad's profile, the configured one before Open
func (gp *GamepadReader) Profile() ControllerProfile {
	id := gp.profile
	if id == "" {
		id = gp.config.Gamepad.Controller
	}
	return GetControllerProfile(id)
}

func (gp *GamepadReader) autoDetect() string {
	// Check common symlinks first
	for _, path := range []string{"/dev/input/gamepad0"} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}

	// Parse /proc/bus/input/devices to find gamepads
	data, err := os.ReadFile("/proc/bus/input/devices")
	if err != nil {
		return ""
	}
	for _, c := range gamepadCandidates(string(data)) {
		path := "/dev/input/" + c.event
		if _, err := os.Stat(path); err == nil { //nolint:gosec // G703: trusted /dev/input path
			log.Printf("Auto-detected gamepad: %s (%s)", c.name, path)
			return path
		}
	}
	return ""
}

type inputCandidate struct {
	name, event string
}

// gamepadCandidates lists gamepad event nodes in /proc/bus/input/devices text
func gamepadCandidates(data string) []inputCandidate {
	var out []inputCandidate
	var name, handler, keys string
	flush := func() {
		// joydev also takes absolute mice and tablets, so require joystick buttons
		if name != "" && strings.Contains(handler, "js") && hasJoystickButtons(keys) {
			for part := range strings.FieldsSeq(handler) {
				if strings.HasPrefix(part, "event") {
					out = append(out, inputCandidate{name, part})
				}
			}
		}
		name, handler, keys = "", "", ""
	}
	for line := range strings.SplitSeq(data, "\n") {
		switch {
		case strings.HasPrefix(line, "N: Name="):
			name = strings.Trim(line[8:], "\"")
		case strings.HasPrefix(line, "H: Handlers="):
			handler = line[12:]
		case strings.HasPrefix(line, "B: KEY="):
			keys = line[7:]
		case line == "":
			flush()
		}
	}
	flush()
	return out
}

// hasJoystickButtons reports whether a "B: KEY=" bitmap sets a code from
// BTN_JOYSTICK (0x120) to 0x13f. Hex words, highest first.
func hasJoystickButtons(keys string) bool {
	words := strings.Fields(keys)
	for code := 0x120; code <= 0x13f; code++ {
		i := len(words) - 1 - code/bits.UintSize
		if i < 0 {
			return false
		}
		w, err := strconv.ParseUint(words[i], 16, bits.UintSize)
		if err == nil && w&(1<<(code%bits.UintSize)) != 0 {
			return true
		}
	}
	return false
}

// feed handles one raw evdev event. After SYN_DROPPED the data up to the
// next SYN_REPORT is partial, so it is skipped and the real state is read.
func (gp *GamepadReader) feed(evType, evCode uint16, value int32) []Action {
	if evType == evdevEV_SYN && evCode == synDropped {
		gp.dropped = true
		return nil
	}
	if gp.dropped {
		if evType == evdevEV_SYN && evCode == synReport {
			gp.dropped = false
			return gp.takeCancel(gp.resync())
		}
		return nil
	}
	var actions []Action
	if a := gp.handleEvent(evType, evCode, value); a.Type != ActionNone {
		actions = append(actions, gp.markNoHold(a))
	}
	return gp.takeCancel(gp.takePendingNav(actions))
}

// markNoHold marks a close press made with another button down: a tap only
func (gp *GamepadReader) markNoHold(a Action) Action {
	a.NoHold = a.Type == ActionCloseDown && gp.otherHeld()
	return a
}

// takeCancel appends a pending cancel of the close button's hold to actions
func (gp *GamepadReader) takeCancel(actions []Action) []Action {
	if gp.cancelPending {
		gp.cancelPending = false
		actions = append(actions, Action{Type: ActionCloseCancel})
	}
	return actions
}

// takePendingNav appends the second move of a nav slant to actions
func (gp *GamepadReader) takePendingNav(actions []Action) []Action {
	actions = append(actions, gp.pendingNav...)
	gp.pendingNav = nil
	return actions
}

// resync reads the real button and axis state after SYN_DROPPED.
// With no device every button counts as released.
func (gp *GamepadReader) resync() []Action {
	log.Printf("Gamepad events dropped by the kernel, reading the pad state again")
	var keys [96]byte
	abs := make(map[uint16]int32)
	if gp.fd == nil {
		return gp.resyncFrom(keys[:], abs)
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(), eviocgkey96,
		uintptr(unsafe.Pointer(&keys[0]))) //nolint:gosec // G103: ioctl requires pointer to kernel struct
	if errno != 0 {
		log.Printf("Gamepad button state not readable (%v), counting every button as released", errno)
		keys = [96]byte{}
	}
	for _, axis := range []uint16{ABS_X, ABS_Y, ABS_RX, ABS_RY, ABS_Z, ABS_RZ, ABS_HAT0X, ABS_HAT0Y} {
		var info [6]int32
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(),
			uintptr(eviocgabsBase+uint32(axis)), //nolint:gosec // G115: axis fits in uint32
			uintptr(unsafe.Pointer(&info[0])))   //nolint:gosec // G103: ioctl requires pointer to kernel struct
		if errno == 0 {
			abs[axis] = info[0]
		}
	}
	return gp.resyncFrom(keys[:], abs)
}

// resyncFrom releases buttons that keys shows released and feeds each
// axis its value. A press lost in the gap stays lost.
func (gp *GamepadReader) resyncFrom(keys []byte, abs map[uint16]int32) []Action {
	var actions []Action
	add := func(a Action) {
		if a.Type != ActionNone {
			actions = append(actions, gp.markNoHold(a))
		}
	}
	for code, held := range gp.btnHeld {
		if held && (int(code/8) >= len(keys) || keys[code/8]&(1<<(code%8)) == 0) {
			log.Printf("Button 0x%x released after the drop", code)
			add(gp.handleButton(code, 0))
		}
	}
	for axis, v := range abs {
		if axis != gp.navAxisX && axis != gp.navAxisY {
			add(gp.handleAxis(axis, v))
		}
	}
	add(gp.syncNav(abs))
	return gp.takePendingNav(actions)
}

// syncNav reads both nav axes from abs before judging them: fed one at a
// time in map order, the hysteresis would read a half-updated stick and a
// slant near a sector edge could come out either way
func (gp *GamepadReader) syncNav(abs map[uint16]int32) Action {
	read := false
	for _, a := range []struct {
		code uint16
		raw  *float64
	}{{gp.navAxisX, &gp.navRawX}, {gp.navAxisY, &gp.navRawY}} {
		if v, ok := abs[a.code]; ok {
			gp.axisState[a.code] = v
			*a.raw = gp.normalizeAxis(a.code, v)
			read = true
		}
	}
	if !read {
		return Action{Type: ActionNone}
	}
	return gp.judgeNav(gp.config.Gamepad.Deadzone)
}

// readAxisInfo queries EVIOCGABS for each axis to get the actual min/max range.
// This handles controllers with different ranges (DS4/DS5: 0-255, Xbox: -32768 to 32767).
func (gp *GamepadReader) readAxisInfo() {
	if gp.fd == nil {
		return
	}
	axes := []uint16{ABS_X, ABS_Y, ABS_RX, ABS_RY, ABS_Z, ABS_RZ}
	gp.hasAxis = make(map[uint16]bool)
	for _, axis := range axes {
		// input_absinfo: value, minimum, maximum, fuzz, flat, resolution (6 x int32)
		var info [6]int32
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL,
			gp.fd.Fd(),
			uintptr(eviocgabsBase+uint32(axis)), //nolint:gosec // G115: axis fits in uint32
			uintptr(unsafe.Pointer(&info[0])))   //nolint:gosec // G103: ioctl requires pointer to kernel struct
		if errno != 0 {
			continue
		}
		axMin, axMax := info[1], info[2]
		// EVIOCGABS succeeds with a zeroed range for axes the device lacks
		if axMax > axMin {
			gp.hasAxis[axis] = true
			gp.axisRanges[axis] = axisRange{axMin, axMax}
			Debugf("Axis 0x%x range: %d to %d, now %d", axis, axMin, axMax, info[0])
		}
	}
	gp.axesKnown = true
}

// Sticks says which sticks the open pad has, both until a pad is open.
// On a DInput layout the right stick is on ABS_Z/ABS_RZ.
// Axes spanning only -1 to 1 are a d-pad (some retro pads use ABS_X/Y),
// not a stick. A 0 to 255 range still counts as a stick.
// previewPad is what auto picks on the open pad, for the settings preview;
// with no pad, both sticks.
func (gp *GamepadReader) previewPad() previewPad {
	p := previewPad{sticks: gp.Sticks()}
	if gp.fd != nil {
		p.detected, p.autoSwapXY, p.autoSwapAB = gp.detected, gp.autoSwapXY, gp.autoSwapAB
	}
	return p
}

func (gp *GamepadReader) Sticks() padSticks {
	if !gp.axesKnown {
		return bothSticks
	}
	stick := func(x, y uint16) bool {
		return gp.hasAxis[x] && gp.hasAxis[y] &&
			gp.axisRanges[x].max-gp.axisRanges[x].min > 2 && gp.axisRanges[y].max-gp.axisRanges[y].min > 2
	}
	return padSticks{
		left:  stick(ABS_X, ABS_Y),
		right: stick(ABS_RX, ABS_RY) || gp.dinputLayout,
	}
}

func (gp *GamepadReader) Grab() {
	if gp.fd == nil || gp.grabbed {
		return
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(), EVIOCGRAB, 1) //nolint:gosec // G115: fd fits in int
	if errno != 0 {
		log.Printf("Warning: could not grab device: %v (another instance may hold the grab)", errno)
	} else {
		gp.grabbed = true
		Debugf("Gamepad grabbed (Shift trigger 0x%x at %d, %s)", gp.shiftAxis, gp.axisState[gp.shiftAxis], onOff(gp.ltActive))
	}
}

func (gp *GamepadReader) Ungrab() {
	if gp.fd == nil || !gp.grabbed {
		return
	}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, gp.fd.Fd(), EVIOCGRAB, 0)
	gp.grabbed = false
	Debugf("Gamepad grab released")
}

func (gp *GamepadReader) Fd() int {
	if gp.fd == nil {
		return -1
	}
	return int(gp.fd.Fd()) //nolint:gosec // G115: fd fits in int
}

func (gp *GamepadReader) ReadEvents() []Action {
	if gp.fd == nil {
		return nil
	}

	var actions []Action
	var buf [24]byte

	for {
		n, err := syscall.Read(int(gp.fd.Fd()), buf[:]) //nolint:gosec // G115: fd fits in int
		if n != 24 || err != nil {
			if err != nil && err != syscall.EAGAIN && err != syscall.EWOULDBLOCK {
				log.Printf("Gamepad disconnected: %v", err)
				gp.Ungrab()
				gp.watch.end()
				_ = gp.fd.Close()
				gp.fd = nil
				gp.mouseX, gp.mouseY, gp.mouseRemX, gp.mouseRemY = 0, 0, 0, 0
				gp.mouseRawX, gp.mouseRawY = 0, 0
				gp.navRawX, gp.navRawY = 0, 0
				gp.pendingNav = nil
				gp.navX = NavAxis{}
				gp.navY = NavAxis{}
				gp.dpadX = NavAxis{}
				gp.dpadY = NavAxis{}
				gp.btnHeld, gp.modeDown = make(map[uint16]bool), make(map[uint16]bool)
				clear(gp.clickDown)
				gp.axisState = make(map[uint16]int32)
				gp.ltActive = false
				gp.trigActive = make(map[uint16]bool)
				gp.comboFirstPress = time.Time{}
				gp.comboFired = false
				gp.comboSwallow = make(map[uint16]bool)
				gp.closeCancelled, gp.cancelPending = false, false
			}
			if err == syscall.EAGAIN || err == syscall.EWOULDBLOCK {
				gp.watch.drainedAll() // read it all: watch for the next event
			} else if gp.fd != nil && n == 0 && err == nil {
				gp.watch.fail() // reads nothing yet polls readable: poll it instead
			}
			break
		}
		evType := binary.LittleEndian.Uint16(buf[16:])
		evCode := binary.LittleEndian.Uint16(buf[18:])
		evValue := int32(binary.LittleEndian.Uint32(buf[20:])) //nolint:gosec // G115: evdev value fits in int32

		actions = append(actions, gp.feed(evType, evCode, evValue)...)
	}

	// Adaptive repeat (stick + d-pad independently)
	now := time.Now()
	for _, pair := range []struct {
		nav   *NavAxis
		isX   bool
		stick bool
	}{
		{&gp.navX, true, true}, {&gp.navY, false, true},
		{&gp.dpadX, true, false}, {&gp.dpadY, false, false},
	} {
		if pair.nav.Direction != 0 && now.Sub(pair.nav.LastMove) >= gp.navInterval(pair.nav, pair.stick) {
			pair.nav.LastMove = now
			a := gp.navAction(pair.isX, pair.nav.Direction, !pair.stick)
			a.Repeat = true
			actions = append(actions, a)
		}
	}

	// Sensitivity is pixels per mouseStep at full push, however often polled.
	// The first pass after a push moves one step.
	if gp.config.Mouse.Enabled && (math.Abs(gp.mouseX) > 0.01 || math.Abs(gp.mouseY) > 0.01) {
		steps, t := 1.0, gp.clock()
		if !gp.mouseLast.IsZero() {
			steps = min(float64(t.Sub(gp.mouseLast))/float64(mouseStep), maxMouseSteps)
		}
		gp.mouseLast = t
		s := float64(gp.config.Mouse.Sensitivity) * steps
		// Shape the deflection, keep the direction. The speed counts only the
		// axes past the deadzone, so a slant moves no faster than it did when
		// the other axis was dropped.
		dz := gp.config.Gamepad.Deadzone
		if m := math.Hypot(gp.mouseX, gp.mouseY); m > 0 {
			s *= mouseCurve(math.Hypot(pastDeadzone(gp.mouseX, dz), pastDeadzone(gp.mouseY, dz)), dz, gp.config.Mouse.Curve) / m
		}
		fx, fy := gp.mouseX*s+gp.mouseRemX, gp.mouseY*s+gp.mouseRemY
		dx, dy := int(fx), int(fy)
		gp.mouseRemX, gp.mouseRemY = fx-float64(dx), fy-float64(dy)
		actions = append(actions, Action{Type: ActionMouseMove, DX: dx, DY: dy})
	} else {
		gp.mouseRemX, gp.mouseRemY = 0, 0
		gp.mouseLast = time.Time{}
	}
	if dx, dy := gp.wheelSteps(); dx != 0 || dy != 0 {
		actions = append(actions, Action{Type: ActionScroll, DX: dx, DY: dy})
	}

	return actions
}

// wheelRate is the wheel's notches per second at full tilt; nav_curve slows a small tilt
const wheelRate = 20.0

// wheelPushed says whether mouse mode's wheel stick is past the deadzone
func (gp *GamepadReader) wheelPushed() bool {
	return gp.mouseMode && math.Hypot(gp.navRawX, gp.navRawY) > gp.config.Gamepad.Deadzone
}

// wheelInstantGap: a push this soon after the last notch gets no instant
// notch, so a stick wobbling on the deadzone's edge does not spray notches
const wheelInstantGap = 150 * time.Millisecond

// wheelSteps is how many notches the wheel turns this pass, from the time
// since the last pass (capped as the pointer's is), so the speed does not
// depend on how often the pad is read. The first pass of a push turns one
// notch at once, on the axis pushed most (the angle is noisy as the stick
// leaves the deadzone). An axis under navAxisOff of the push counts as 0, so
// a straight push scrolls straight. Push up scrolls up.
func (gp *GamepadReader) wheelSteps() (dx, dy int) {
	if !gp.wheelPushed() {
		gp.wheelRemX, gp.wheelRemY, gp.wheelLast = 0, 0, time.Time{}
		return 0, 0
	}
	x, y, dz := gp.navRawX, gp.navRawY, gp.config.Gamepad.Deadzone
	r := math.Hypot(x, y)
	var fx, fy float64
	if math.Abs(x) >= navAxisOff*r {
		fx = x / r
	}
	if math.Abs(y) >= navAxisOff*r {
		fy = -y / r
	}
	t := gp.clock()
	if gp.wheelLast.IsZero() {
		gp.wheelLast = t
		gp.wheelRemX, gp.wheelRemY = 0, 0
		if !gp.wheelNotch.IsZero() && t.Sub(gp.wheelNotch) < wheelInstantGap {
			return 0, 0
		}
		gp.wheelNotch = t
		if math.Abs(x) > math.Abs(y) {
			return int(math.Copysign(1, x)), 0
		}
		return 0, int(math.Copysign(1, -y))
	}
	steps := min(float64(t.Sub(gp.wheelLast))/float64(mouseStep), maxMouseSteps)
	gp.wheelLast = t
	n := wheelRate * navCurveFactor(stickTilt(r, dz), gp.config.Gamepad.NavCurve) * steps * mouseStep.Seconds()
	ax, ay := fx*n+gp.wheelRemX, fy*n+gp.wheelRemY
	dx, dy = int(ax), int(ay)
	gp.wheelRemX, gp.wheelRemY = ax-float64(dx), ay-float64(dy)
	if dx != 0 || dy != 0 {
		gp.wheelNotch = t
	}
	return dx, dy
}

// pastDeadzone is v, or 0 inside the deadzone
func pastDeadzone(v, dz float64) float64 {
	if math.Abs(v) < dz {
		return 0
	}
	return v
}

// mouseAxisSnap: while the stick is past the deadzone, an axis under this
// counts as 0, so a straight push with some thumb wobble moves straight
const mouseAxisSnap = 0.1

// setMouse moves the pointer while one axis is past the deadzone, so a
// stick resting off center on a diagonal stays still. The other axis then
// gives the direction too, so a slant moves the way the stick points.
func (gp *GamepadReader) setMouse(dz float64) {
	if max(math.Abs(gp.mouseRawX), math.Abs(gp.mouseRawY)) < dz {
		gp.mouseX, gp.mouseY = 0, 0
		return
	}
	snap := min(dz, mouseAxisSnap)
	gp.mouseX, gp.mouseY = gp.mouseRawX, gp.mouseRawY
	if math.Abs(gp.mouseX) < snap {
		gp.mouseX = 0
	}
	if math.Abs(gp.mouseY) < snap {
		gp.mouseY = 0
	}
}

func (gp *GamepadReader) handleEvent(evType, evCode uint16, value int32) Action {
	switch evType {
	case evdevEV_KEY:
		return gp.handleButton(evCode, value)
	case evdevEV_ABS:
		return gp.handleAxis(evCode, value)
	}
	return Action{Type: ActionNone}
}

func (gp *GamepadReader) handleButton(code uint16, value int32) Action {
	pressed := value == 1

	gp.btnHeld[code] = pressed
	if pressed && !gp.rawButtons {
		if gp.actionMap.BtnPress[code] == ActionCloseDown {
			gp.closeCancelled = false
		} else {
			gp.cancelClose()
		}
	}

	if toggle := gp.checkCombo(); toggle.Type != ActionNone {
		return toggle
	}
	if !pressed && gp.comboSwallow[code] {
		delete(gp.comboSwallow, code)
		delete(gp.clickDown, code)
		return Action{Type: ActionNone}
	}

	stale := gp.modeDown[code]
	gp.modeDown[code] = gp.mouseMode && pressed
	if stale && !pressed && !gp.mouseMode {
		return gp.release(code, gp.modeMap.BtnRelease[code]) // types nothing; lets go of a click pressed as the mode ended
	}
	if code == gp.pressBtn && !gp.mouseMode {
		if pressed {
			Debugf("Button 0x%x pressed (press btn)", code)
			return Action{Type: ActionPressStart}
		}
		return Action{Type: ActionPress}
	}

	// DS3 reports D-pad as buttons instead of HAT axes
	switch code {
	case BTN_DPAD_UP:
		if pressed {
			return gp.updateNav(&gp.dpadY, -1, false, "D-pad Y")
		}
		return gp.updateNav(&gp.dpadY, 0, false, "D-pad Y")
	case BTN_DPAD_DOWN:
		if pressed {
			return gp.updateNav(&gp.dpadY, 1, false, "D-pad Y")
		}
		return gp.updateNav(&gp.dpadY, 0, false, "D-pad Y")
	case BTN_DPAD_LEFT:
		if pressed {
			return gp.updateNav(&gp.dpadX, -1, true, "D-pad X")
		}
		return gp.updateNav(&gp.dpadX, 0, true, "D-pad X")
	case BTN_DPAD_RIGHT:
		if pressed {
			return gp.updateNav(&gp.dpadX, 1, true, "D-pad X")
		}
		return gp.updateNav(&gp.dpadX, 0, true, "D-pad X")
	}

	if gp.rawButtons {
		return Action{Type: ActionButton, Code: code, Pressed: pressed}
	}

	if pressed {
		if action, ok := gp.actionMap.BtnPress[code]; ok {
			Debugf("Button 0x%x → action %d", code, action)
			return gp.press(code, action)
		}
		Debugf("Button 0x%x pressed (unmapped)", code)
	} else {
		if action, ok := gp.actionMap.BtnRelease[code]; ok {
			return gp.release(code, action)
		}
	}
	return Action{Type: ActionNone}
}

// press is the action of a button or trigger (by its code) going down
func (gp *GamepadReader) press(code uint16, action ActionType) Action {
	if action == ActionLeftClick || action == ActionRightClick {
		gp.clickDown[code] = action
	}
	return Action{Type: action}
}

// release is the action of a button or trigger going up. A click has up to three buttons: the last one held lets go.
func (gp *GamepadReader) release(code uint16, action ActionType) Action {
	delete(gp.clickDown, code)
	down := map[ActionType]ActionType{ActionLeftClickRelease: ActionLeftClick, ActionRightClickRelease: ActionRightClick}[action]
	for _, held := range gp.clickDown {
		if held == down {
			return Action{Type: ActionNone}
		}
	}
	return Action{Type: action}
}

// normalizeAxis maps a raw axis value to -1.0..1.0 using the axis's actual range.
func (gp *GamepadReader) normalizeAxis(code uint16, value int32) float64 {
	r, ok := gp.axisRanges[code]
	if !ok || r.max <= r.min {
		return 0
	}
	// Map [min, max] to [-1.0, 1.0]
	return (float64(value-r.min)/float64(r.max-r.min))*2.0 - 1.0
}

func (gp *GamepadReader) handleAxis(code uint16, value int32) Action {
	dz := gp.config.Gamepad.Deadzone
	norm := gp.normalizeAxis(code, value)

	was := gp.axisDown(code)
	gp.axisState[code] = value
	if !gp.rawButtons {
		if gp.actionMap.AxisActions[code] == ActionCloseDown {
			if !gp.trigActive[code] && gp.axisDown(code) {
				gp.closeCancelled = false
			}
		} else if !was && gp.axisDown(code) {
			// only a trigger or hat going down: a held trigger's jitter is no press
			gp.cancelClose()
		}
	}

	// Check combo on axis events that could be combo-relevant (d-pad, triggers)
	if code == ABS_HAT0X || code == ABS_HAT0Y || code == ABS_Z || code == ABS_RZ {
		if toggle := gp.checkCombo(); toggle.Type != ActionNone {
			return toggle
		}
	}

	switch code {
	case gp.navAxisX, gp.navAxisY: // Nav stick
		if code == gp.navAxisX {
			gp.navRawX = norm
		} else {
			gp.navRawY = norm
		}
		return gp.judgeNav(dz)
	case ABS_HAT0X: // D-pad: separate axis to avoid stick jitter interference
		return gp.updateNav(&gp.dpadX, int(value), true, "D-pad X")
	case ABS_HAT0Y:
		return gp.updateNav(&gp.dpadY, int(value), false, "D-pad Y")
	case gp.mouseAxisX: // Mouse stick X
		gp.mouseRawX = norm
		gp.setMouse(dz)
	case gp.mouseAxisY: // Mouse stick Y
		gp.mouseRawY = norm
		gp.setMouse(dz)
	default:
		// Check if this axis is mapped to an action (triggers)
		if action, ok := gp.actionMap.AxisActions[code]; ok {
			active := gp.normalizeAxis(code, value) > -0.4 // triggers: -1.0 (released) to 1.0 (full), fire at ~30%
			if code == gp.shiftAxis {
				// Shift is hold-based: on/off
				if active != gp.ltActive {
					gp.ltActive = active
					Debugf("Shift trigger 0x%x %s (%d)", code, onOff(active), value)
					if active {
						return Action{Type: ActionShiftOn}
					}
					return Action{Type: ActionShiftOff}
				}
			} else {
				// Other triggers: fire once on press (edge detection)
				if active && !gp.trigActive[code] {
					gp.trigActive[code] = true
					Debugf("Trigger 0x%x pressed (%d)", code, value)
					return gp.press(code, action)
				} else if !active && gp.trigActive[code] {
					gp.trigActive[code] = false
					Debugf("Trigger 0x%x released (%d)", code, value)
					if releaseAction, ok := gp.actionMap.AxisRelease[code]; ok {
						return gp.release(code, releaseAction)
					}
				}
			}
		}
	}
	return Action{Type: ActionNone}
}

// axisDown says whether an axis is a button held: the d-pad hat off center, or
// a trigger past 30%. Sticks never count, so drift cannot cancel a hold.
func (gp *GamepadReader) axisDown(code uint16) bool {
	v, read := gp.axisState[code]
	if !read || gp.axesKnown && !gp.hasAxis[code] && code != ABS_HAT0X && code != ABS_HAT0Y {
		return false // a trigger not read yet is not held, whatever its range
	}
	switch code {
	case ABS_HAT0X, ABS_HAT0Y:
		return v != 0
	case ABS_Z, ABS_RZ:
		return !gp.dinputLayout && gp.normalizeAxis(code, v) > -0.4
	}
	return false
}

// closeHeld says whether the close button (or its trigger) is down
func (gp *GamepadReader) closeHeld() bool {
	for code, a := range gp.actionMap.BtnPress {
		if a == ActionCloseDown && gp.btnHeld[code] {
			return true
		}
	}
	for axis, a := range gp.actionMap.AxisActions {
		if a == ActionCloseDown && gp.axisDown(axis) {
			return true
		}
	}
	return false
}

// otherHeld says whether a button, d-pad direction or trigger other than the
// close button is down: the hold counts only with the close button alone
func (gp *GamepadReader) otherHeld() bool {
	for code, held := range gp.btnHeld {
		if held && gp.actionMap.BtnPress[code] != ActionCloseDown {
			return true
		}
	}
	for _, axis := range []uint16{ABS_HAT0X, ABS_HAT0Y, ABS_Z, ABS_RZ} {
		if gp.actionMap.AxisActions[axis] != ActionCloseDown && gp.axisDown(axis) {
			return true
		}
	}
	return false
}

// cancelClose cancels the close button's hold, once, if it is down
func (gp *GamepadReader) cancelClose() {
	if !gp.closeCancelled && gp.closeHeld() {
		gp.closeCancelled = true
		gp.cancelPending = true
	}
}

// judgeNav sets both nav axes from the stick: one axis event can change the
// other axis's direction (a slant crossing a sector edge). The second move
// waits in pendingNav for feed to collect.
func (gp *GamepadReader) judgeNav(dz float64) Action {
	if gp.mouseMode {
		return Action{Type: ActionNone} // the wheel: ReadEvents turns it
	}
	d := navDirs(gp.navRawX, gp.navRawY, dz, [2]int{gp.navX.Direction, gp.navY.Direction})
	tilt := stickTilt(math.Hypot(gp.navRawX, gp.navRawY), dz)
	gp.navX.Tilt, gp.navY.Tilt = tilt, tilt
	ax := gp.updateNav(&gp.navX, d[0], true, "Stick X")
	ay := gp.updateNav(&gp.navY, d[1], false, "Stick Y")
	if ax.Type == ActionNone {
		return ay
	}
	if ay.Type != ActionNone {
		gp.pendingNav = append(gp.pendingNav, ay)
	}
	return ax
}

// navAxisOn and navAxisOff: an axis counts while it is this share of the
// stick's push. 0.5 gives 60 degree straight sectors and 30 degree diagonals;
// an axis already on holds down to 0.42 (25 degrees), so a thumb wobbling on
// a sector edge does not fire moves.
const navAxisOn, navAxisOff = 0.5, 0.42

// navDirs gives the nav stick's direction on each axis. The stick counts once
// it is past dz from the center in any direction (a circle).
func navDirs(x, y, dz float64, was [2]int) [2]int {
	r := math.Hypot(x, y)
	if r <= dz {
		return [2]int{}
	}
	var d [2]int
	for i, v := range [2]float64{x, y} {
		share := navAxisOn
		if was[i] != 0 && (v > 0) == (was[i] > 0) {
			share = navAxisOff
		}
		if math.Abs(v) > share*r {
			d[i] = 1
			if v < 0 {
				d[i] = -1
			}
		}
	}
	return d
}

// navAction is a move of the cursor, or in mouse mode an arrow key from the d-pad
func (gp *GamepadReader) navAction(isX bool, dir int, dpad bool) Action {
	a := Action{Type: ActionNavigate}
	if gp.mouseMode && dpad {
		a.Type = ActionArrow
	}
	if isX {
		a.DX = dir
	} else {
		a.DY = dir
	}
	return a
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (gp *GamepadReader) updateNav(nav *NavAxis, direction int, isX bool, name string) Action {
	if direction != nav.Direction {
		nav.Direction = direction
		Debugf("%s direction %d", name, direction)
		if direction != 0 {
			now := time.Now()
			nav.HeldSince = now
			nav.LastMove = now
			return gp.navAction(isX, direction, nav == &gp.dpadX || nav == &gp.dpadY)
		}
		nav.HeldSince = time.Time{}
	}
	return Action{Type: ActionNone}
}

// checkCombo returns ActionToggle once, when every combo button is held within
// the window. The timer starts on the first press; after it expires, a release
// is needed to retry.
func (gp *GamepadReader) checkCombo() Action {
	if len(gp.comboButtons) == 0 {
		return Action{Type: ActionNone}
	}

	allHeld := true
	anyHeld := false
	for _, cb := range gp.comboButtons {
		if gp.isComboButtonHeld(cb) {
			anyHeld = true
		} else {
			allHeld = false
		}
	}

	if !anyHeld {
		// Full release: reset everything
		gp.comboFired = false
		gp.comboFirstPress = time.Time{}
		return Action{Type: ActionNone}
	}

	if !allHeld {
		// Partial hold: start timer on first press, reset edge trigger
		gp.comboFired = false
		if gp.comboFirstPress.IsZero() {
			gp.comboFirstPress = time.Now()
		}
		return Action{Type: ActionNone}
	}

	// All held
	if gp.comboFired {
		return Action{Type: ActionNone}
	}
	if gp.comboFirstPress.IsZero() {
		gp.comboFirstPress = time.Now()
	}
	if time.Since(gp.comboFirstPress) <= time.Duration(gp.comboPeriodMs)*time.Millisecond {
		gp.comboFired = true
		// The combo's buttons are swallowed so their release does nothing
		for _, cb := range gp.comboButtons {
			for _, code := range cb.BtnCodes {
				if gp.btnHeld[code] {
					gp.comboSwallow[code] = true
				}
			}
		}
		Debugf("Toggle combo fired: %s", gp.config.Gamepad.ToggleCombo)
		return Action{Type: ActionToggle}
	}
	// Window expired while buttons still held: wait for release before allowing retry
	return Action{Type: ActionNone}
}

// isComboButtonHeld checks if a single combo button is currently satisfied.
// A button is satisfied if any of its BtnCodes are held OR its axis matches.
// Analog triggers use the same 30% threshold as action detection to avoid noise.
func (gp *GamepadReader) isComboButtonHeld(cb ComboButton) bool {
	for _, code := range cb.BtnCodes {
		if gp.btnHeld[code] {
			return true
		}
	}
	// Check axis (d-pad or analog trigger)
	if gp.dinputLayout && (cb.AxisCode == ABS_Z || cb.AxisCode == ABS_RZ) {
		return false // Z/RZ are the right stick on DInput pads
	}
	if cb.AxisCode != 0 {
		axisVal := gp.axisState[cb.AxisCode]
		if cb.AxisVal < 0 && axisVal < 0 {
			return true // d-pad up or left
		}
		if cb.AxisVal > 0 {
			// Triggers (ABS_Z, ABS_RZ): use threshold to avoid noise near zero
			// D-pad down/right (ABS_HAT0X/Y = 1): any positive value suffices
			if cb.AxisCode == ABS_Z || cb.AxisCode == ABS_RZ {
				return gp.normalizeAxis(cb.AxisCode, axisVal) > -0.4
			}
			return axisVal > 0
		}
	}
	return false
}

func (gp *GamepadReader) SetSensitivity(value int) {
	gp.config.Mouse.Sensitivity = value
}

// NeedsPolling returns true when cached stick state requires continuous polling
// (mouse movement or nav repeat active).
func (gp *GamepadReader) NeedsPolling() bool {
	if gp.fd == nil {
		return false
	}
	if gp.config.Mouse.Enabled && (math.Abs(gp.mouseX) > 0.01 || math.Abs(gp.mouseY) > 0.01) || gp.wheelPushed() {
		return true
	}
	for _, nav := range []*NavAxis{&gp.navX, &gp.navY, &gp.dpadX, &gp.dpadY} {
		if nav.Direction != 0 {
			return true
		}
	}
	return false
}

// AnyButtonHeld reports whether any button, d-pad direction or trigger (past
// 30%) is held. The deferred grab waits on it, so other readers of the device
// (evsieve, mappers) see the release events and keep no stuck button state.
func (gp *GamepadReader) AnyButtonHeld() bool {
	if gp.fd == nil {
		return false
	}
	for _, held := range gp.btnHeld {
		if held {
			return true
		}
	}
	if gp.axisState[ABS_HAT0X] != 0 || gp.axisState[ABS_HAT0Y] != 0 {
		return true
	}
	// On DInput pads Z/RZ are the right stick (resting mid-range) and the
	// digital triggers are already covered by btnHeld above.
	if gp.dinputLayout {
		return false
	}
	for _, axis := range []uint16{ABS_Z, ABS_RZ} {
		r, ok := gp.axisRanges[axis]
		if !ok {
			continue
		}
		span := float64(r.max - r.min)
		if span <= 0 {
			continue
		}
		norm := float64(gp.axisState[axis]-r.min) / span
		if norm > 0.3 {
			return true
		}
	}
	return false
}

// Reconnect attempts to re-open the gamepad after a disconnect.
// Tries the configured device path first, then auto-detect.
func (gp *GamepadReader) Reconnect() bool {
	if gp.fd != nil {
		return true
	}
	Debugf("Attempting gamepad reconnect...")
	path := gp.config.Gamepad.Device
	if path == "" {
		path = gp.autoDetect()
	}
	if path == "" {
		return false
	}
	return gp.Open(path)
}

// Ready fires when the pad has events. ok is false if the fd cannot be
// watched, so poll. Nil channel with no pad: only the reconnect timer.
func (gp *GamepadReader) Ready() (ch <-chan struct{}, ok bool) {
	if gp.fd == nil {
		return nil, true
	}
	if gp.watch.broken() {
		return nil, false
	}
	return gp.watch.ready, true
}

func (gp *GamepadReader) Close() {
	gp.Ungrab()
	if gp.fd != nil {
		gp.watch.end()
		_ = gp.fd.Close()
	}
}

// isUserInGroup and logPermissionFix are in util.go
