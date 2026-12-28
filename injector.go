package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const (
	uinputPath = "/dev/uinput"
	uinputName = "gamepad-osk"
	evKey      = 0x01
	evRel      = 0x02
	evSyn      = 0x00
	relX       = 0x00
	relY       = 0x01
	relHWheel  = 0x06
	relWheel   = 0x08
	synReport  = 0x00

	// uinput ioctls (linux/uinput.h)
	uiSetEvbit   = 0x40045564 // _IOW('U', 100, int)
	uiSetKeybit  = 0x40045565 // _IOW('U', 101, int)
	uiSetRelbit  = 0x40045566 // _IOW('U', 102, int)
	uiDevSetup   = 0x405c5503 // _IOW('U', 3, struct uinput_setup)
	uiDevCreate  = 0x5501     // _IO('U', 1)
	uiDevDestroy = 0x5502     // _IO('U', 2)
	busUSB       = 0x03
)

// Mirrors struct uinput_setup (92 bytes).
type uinputSetup struct {
	bustype, vendor, product, version uint16
	name                              [80]byte
	ffEffectsMax                      uint32
}

// Ioctls that declare keys 1-248, five mouse buttons, the two mouse axes and both wheels.
func uinputCaps() [][2]uintptr {
	caps := [][2]uintptr{{uiSetEvbit, evKey}, {uiSetEvbit, evRel}, {uiSetEvbit, evSyn}}
	for k := uintptr(1); k < 249; k++ {
		caps = append(caps, [2]uintptr{uiSetKeybit, k})
	}
	for _, b := range []uintptr{0x110, 0x111, 0x112, 0x113, 0x114} { // BTN_LEFT, RIGHT, MIDDLE, SIDE, EXTRA
		caps = append(caps, [2]uintptr{uiSetKeybit, b})
	}
	for _, r := range []uintptr{relX, relY, relHWheel, relWheel} {
		caps = append(caps, [2]uintptr{uiSetRelbit, r})
	}
	return caps
}

func ioctl(fd int, req, arg uintptr) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, arg); errno != 0 {
		return errno
	}
	return nil
}

// ioctl with a pointer converted inside the call, so it stays valid if the stack moves.
func ioctlPtr(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

// Returns the fd, or -1 (open failed), -2 (setup) or -3 (create).
func createUinputDevice() int {
	fd, err := syscall.Open(uinputPath, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1
	}
	for _, c := range uinputCaps() {
		_ = ioctl(fd, c[0], c[1])
	}
	setup := uinputSetup{bustype: busUSB, vendor: 0x1234, product: 0x5678, version: 1}
	copy(setup.name[:], uinputName)
	if ioctlPtr(fd, uiDevSetup, unsafe.Pointer(&setup)) != nil { //nolint:gosec // G103: ioctl requires pointer to kernel struct
		_ = syscall.Close(fd)
		return -2
	}
	if ioctl(fd, uiDevCreate, 0) != nil {
		_ = syscall.Close(fd)
		return -3
	}
	return fd
}

// accentMethod types one character. False means it sent nothing, so the next method may try.
type accentMethod func(codepoint int) bool

type Injector struct {
	fd      *os.File
	accents []accentMethod // tried in order, before the character codes
	layout  string         // the layout setting: where a character is when the desktop does not say
}

// accentMethods lists the ways to type an accent as text, for the accents setting.
func (inj *Injector) accentMethods(setting string) []accentMethod {
	if setting == "codes" {
		return nil
	}
	return []accentMethod{typeVirtualKeyboard, inj.typeX11, typeKWin}
}

func NewInjector(cfg KeysConfig) (*Injector, error) {
	cfd := createUinputDevice()
	if cfd < 0 {
		return nil, uinputError(cfd)
	}

	fd := os.NewFile(uintptr(cfd), uinputPath)
	time.Sleep(50 * time.Millisecond)

	return newInjector(fd, cfg), nil
}

func newInjector(fd *os.File, cfg KeysConfig) *Injector {
	inj := &Injector{fd: fd, layout: cfg.Layout}
	inj.accents = inj.accentMethods(cfg.Accents)
	return inj
}

// uinputError returns a short single-line error for the injector failure.
// Callers log the fix with logPermissionFix.
func uinputError(code int) error {
	if _, err := os.Stat(uinputPath); os.IsNotExist(err) {
		return errors.New("/dev/uinput not found; run: sudo modprobe uinput")
	}
	f, err := os.OpenFile(uinputPath, os.O_RDWR, 0) //nolint:gosec // G304: path is constant
	if err != nil && os.IsPermission(err) {
		return errors.New("cannot open /dev/uinput: permission denied")
	}
	if f != nil {
		_ = f.Close()
	}
	return fmt.Errorf("uinput device setup failed (code %d)", code)
}

// keyHoldDuration is the press-to-release delay. Some SDL games drop
// sub-millisecond events for Enter, Backspace and Esc; xdotool also holds 12 ms.
var keyHoldDuration = 12 * time.Millisecond // a var so tests can set 0

func (inj *Injector) PressKey(code int, modifiers []int) {
	Debugf("Inject key=%d mods=%v", code, modifiers)
	for _, m := range modifiers {
		inj.writeEvent(evKey, uint16(m), 1) //nolint:gosec // G115: evdev key codes fit in uint16
	}
	inj.syn()
	inj.writeEvent(evKey, uint16(code), 1) //nolint:gosec // G115: evdev key codes fit in uint16
	inj.syn()
	time.Sleep(keyHoldDuration)
	inj.writeEvent(evKey, uint16(code), 0) //nolint:gosec // G115: evdev key codes fit in uint16
	inj.syn()
	for _, m := range modifiers {
		inj.writeEvent(evKey, uint16(m), 0) //nolint:gosec // G115: evdev key codes fit in uint16
	}
	inj.syn()
}

// shortcutChars are the letters of the shortcut row: on a French keyboard the key at Z's place types w.
var shortcutChars = map[int]rune{KEY_Z: 'z', KEY_Y: 'y', KEY_X: 'x', KEY_A: 'a', KEY_C: 'c', KEY_V: 'v'}

// PressShortcut is PressKey for a shortcut such as Undo: it presses the key that has the letter in the
// desktop's keyboard layout.
func (inj *Injector) PressShortcut(code int, modifiers []int) {
	char, ok := shortcutChars[code]
	if ok {
		code, _ = keyOf(layoutFor(inj.layout), char)
	}

	switch {
	case ok && onX11():
		code = x11KeyFor(uinputName, char, code)
	case ok && os.Getenv("WAYLAND_DISPLAY") != "":
		// Sway and others give the keymap of the keyboard used last: these presses make it ours.
		// PressKey repeats them, which the kernel drops.
		for _, m := range modifiers {
			inj.writeEvent(evKey, uint16(m), 1) //nolint:gosec // G115: evdev key codes fit in uint16
		}
		inj.syn()
		time.Sleep(keyHoldDuration) // the compositor must see them before the request
		code = keymapKeyFor(waylandKeymap(), char, code, kwinLayout)
	}
	inj.PressKey(code, modifiers)
}

func (inj *Injector) TypeUnicode(codepoint int) {
	if !inj.typeText(codepoint) {
		Debugf("Accent %c: sent as a Ctrl+Shift+U code", codepoint)
		inj.typeCode(codepoint)
	}
}

// typeText types a character as text, false when the desktop has no way to
func (inj *Injector) typeText(codepoint int) bool {
	for _, m := range inj.accents {
		if m(codepoint) {
			Debugf("Accent %c: typed as text", codepoint)
			return true
		}
	}
	return false
}

// typeCode sends Ctrl+Shift+U, hex digits, Enter (GTK/Qt Unicode input)
func (inj *Injector) typeCode(codepoint int) {
	inj.writeEvent(evKey, KEY_LEFTCTRL, 1)
	inj.writeEvent(evKey, KEY_LEFTSHIFT, 1)
	inj.syn()
	inj.writeEvent(evKey, KEY_U, 1)
	inj.syn()
	inj.writeEvent(evKey, KEY_U, 0)
	inj.syn()
	inj.writeEvent(evKey, KEY_LEFTSHIFT, 0)
	inj.writeEvent(evKey, KEY_LEFTCTRL, 0)
	inj.syn()

	time.Sleep(20 * time.Millisecond)

	hexStr := fmt.Sprintf("%04x", codepoint)
	layout := layoutFor(inj.layout)
	_, shift := keyOf(layout, '0')
	if shift { // French digits. Held to the end: letting go of Shift ends the code early.
		inj.writeEvent(evKey, KEY_LEFTSHIFT, 1)
		inj.syn()
	}
	for _, ch := range hexStr {
		code, _ := keyOf(layout, ch)
		inj.writeEvent(evKey, uint16(code), 1) //nolint:gosec // G115: evdev key codes fit in uint16
		inj.syn()
		inj.writeEvent(evKey, uint16(code), 0) //nolint:gosec // G115: evdev key codes fit in uint16
		inj.syn()
	}

	inj.writeEvent(evKey, KEY_ENTER, 1)
	inj.syn()
	inj.writeEvent(evKey, KEY_ENTER, 0)
	inj.syn()
	if shift {
		inj.writeEvent(evKey, KEY_LEFTSHIFT, 0)
		inj.syn()
	}
}

func (inj *Injector) HoldKey(code int) {
	Debugf("Inject hold key=%d", code)
	inj.writeEvent(evKey, uint16(code), 1) //nolint:gosec // G115: evdev key codes fit in uint16
	inj.syn()
}

func (inj *Injector) ReleaseKey(code int) {
	Debugf("Inject release key=%d", code)
	inj.writeEvent(evKey, uint16(code), 0) //nolint:gosec // G115: evdev key codes fit in uint16
	inj.syn()
}

func (inj *Injector) ClickMouse(button uint16, pressed bool) {
	val := int32(0)
	if pressed {
		val = 1
	}
	inj.writeEvent(evKey, button, val)
	inj.syn()
}

func (inj *Injector) MoveMouse(dx, dy int) {
	if dx != 0 {
		inj.writeEvent(evRel, relX, int32(dx)) //nolint:gosec // G115: a few pixels per pass
	}
	if dy != 0 {
		inj.writeEvent(evRel, relY, int32(dy)) //nolint:gosec // G115: a few pixels per pass
	}
	if dx != 0 || dy != 0 {
		inj.syn()
	}
}

// Scroll turns the wheel: dy > 0 up, dx > 0 right, in notches
func (inj *Injector) Scroll(dx, dy int) {
	if dy != 0 {
		inj.writeEvent(evRel, relWheel, int32(dy)) //nolint:gosec // G115: a few notches per pass
	}
	if dx != 0 {
		inj.writeEvent(evRel, relHWheel, int32(dx)) //nolint:gosec // G115: a few notches per pass
	}
	if dx != 0 || dy != 0 {
		inj.syn()
	}
}

func (inj *Injector) Close() {
	if inj.fd != nil {
		_ = ioctl(int(inj.fd.Fd()), uiDevDestroy, 0)
		_ = inj.fd.Close()
		inj.fd = nil
	}
}

func (inj *Injector) writeEvent(evType uint16, code uint16, value int32) {
	// struct input_event on x86_64: sec(8) + usec(8) + type(2) + code(2) + value(4) = 24 bytes
	var buf [24]byte
	binary.LittleEndian.PutUint16(buf[16:], evType)
	binary.LittleEndian.PutUint16(buf[18:], code)
	binary.LittleEndian.PutUint32(buf[20:], uint32(value)) //nolint:gosec // G115: same bits, as the kernel reads them
	_, _ = inj.fd.Write(buf[:])
}

func (inj *Injector) syn() {
	inj.writeEvent(evSyn, synReport, 0)
}
