package main

/*
#cgo pkg-config: x11
#include <X11/XKBlib.h>
#include <X11/Xlib.h>
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// From XInput2.h: the app does not link libXi, which SDL loads the same way.
#define XA_ALL_DEVICES 0
#define XA_SLAVE_KEYBOARD 4
typedef struct {
    int deviceid;
    char *name;
    int use;
    int attachment;
    Bool enabled;
    int num_classes;
    void **classes;
} xa_device;

// xa_reads_device returns the id of the input device called name if X takes keys from it. 0: it does not.
static int xa_reads_device(Display *d, const char *name) {
    static int (*version)(Display *, int *, int *);
    static xa_device *(*query)(Display *, int, int *);
    static void (*release)(xa_device *);
    static int loaded = 0; // -1: no libXi
    if (!loaded) {
        void *lib = dlopen("libXi.so.6", RTLD_NOW);
        if (lib) {
            *(void **)&version = dlsym(lib, "XIQueryVersion");
            *(void **)&query = dlsym(lib, "XIQueryDevice");
            *(void **)&release = dlsym(lib, "XIFreeDeviceInfo");
        }
        loaded = version && query && release ? 1 : -1;
    }
    int op, event, error, major = 2, minor = 0, n = 0, found = 0;
    if (loaded < 0 || !XQueryExtension(d, "XInputExtension", &op, &event, &error)) return 0;
    if (version(d, &major, &minor) != Success) return 0;
    xa_device *devices = query(d, XA_ALL_DEVICES, &n);
    if (!devices) return 0;
    for (int i = 0; i < n; i++)
        if (devices[i].use == XA_SLAVE_KEYBOARD && devices[i].enabled && strcmp(devices[i].name, name) == 0) found = devices[i].deviceid;
    release(devices);
    return found;
}

static int xa_is_xwayland(Display *d) {
    int op, event, error;
    return XQueryExtension(d, "XWAYLAND", &op, &event, &error);
}

// xa_free_keycode finds the highest keycode with no character that a uinput key (evdev code = keycode - 8,
// at most 247) can press. 0: none.
static int xa_free_keycode(Display *d) {
    int min, max, per;
    XDisplayKeycodes(d, &min, &max);
    KeySym *map = XGetKeyboardMapping(d, (KeyCode)min, max - min + 1, &per);
    if (!map) return 0;
    int found = 0;
    for (int kc = max; kc >= min && kc > 8 && !found; kc--) {
        found = kc;
        for (int i = 0; i < per; i++)
            if (map[(kc - min) * per + i] != NoSymbol) found = 0;
    }
    XFree(map);
    return found;
}

// Xlib ends the app on an error, such as a full server. While we borrow a key, our own errors only set xa_failed.
static Display *xa_display;
static XErrorHandler xa_previous;
static int xa_failed;

static int xa_on_error(Display *d, XErrorEvent *e) {
    if (d != xa_display) return xa_previous(d, e);
    xa_failed = 1;
    return 0;
}

static Display *xa_open(void) {
    Display *d = XOpenDisplay(NULL);
    if (!d) return NULL;
    xa_display = d;
    xa_failed = 0;
    xa_previous = XSetErrorHandler(xa_on_error);
    return d;
}

static void xa_close(Display *d) {
    XSync(d, False); // late errors
    XSetErrorHandler(xa_previous);
    xa_display = NULL;
    XCloseDisplay(d);
}

static int xa_has_failed(Display *d) {
    XSync(d, False);
    return xa_failed;
}

// The character goes in twice: alone it gets a shifted form, and X then makes É an é.
static void xa_set_key(Display *d, int keycode, unsigned long sym) {
    KeySym syms[2] = {sym, sym};
    XChangeKeyboardMapping(d, keycode, 2, syms, 1);
    XSync(d, False);
}

// xa_caps reports whether Caps Lock is on.
static int xa_caps(Display *d) {
    XkbStateRec state;
    return XkbGetState(d, XkbUseCoreKbd, &state) == Success && (state.locked_mods & LockMask) != 0;
}

static void xa_set_caps(Display *d, int on) {
    XkbLockModifiers(d, XkbUseCoreKbd, LockMask, on ? LockMask : 0);
    XSync(d, False);
}

static int xa_gives(XkbDescPtr map, int keycode, int group, KeySym sym) {
    int groups = XkbKeyNumGroups(map, keycode);
    return groups > 0 && XkbKeySymEntry(map, keycode, 0, group % groups) == sym;
}

// xa_key_for finds the key that gives sym without Shift on the keyboard called device: usual if it does.
// The layout in use comes first, then the others: with a Russian one in use, apps read Ctrl+Z from a Latin one.
// 0: no key does.
static int xa_key_for(Display *d, int device, unsigned long sym, int usual) {
    XkbStateRec state;
    if (XkbGetState(d, XkbUseCoreKbd, &state) != Success) return 0;
    XkbDescPtr map = XkbGetMap(d, XkbKeyTypesMask | XkbKeySymsMask, (unsigned)device);
    if (!map) return 0;
    int found = 0;
    for (int i = -1; i < XkbNumKbdGroups && !found; i++) {
        int group = i < 0 ? state.group : i;
        if (xa_gives(map, usual, group, sym)) found = usual;
        for (int kc = map->min_key_code; kc <= map->max_key_code && !found; kc++)
            if (xa_gives(map, kc, group, sym)) found = kc;
    }
    XkbFreeClientMap(map, 0, True);
    return found;
}
*/
import "C"

import (
	"os"
	"slices"
	"strings"
	"time"
	"unsafe"
)

// x11Keymap lends a spare key to a character.
type x11Keymap interface {
	borrow(codepoint int) (key int) // the evdev code, 0 if it could not
	giveBack()
}

type x11Display struct {
	d       *C.Display
	keycode C.int
	caps    bool
}

func (x *x11Display) borrow(codepoint int) int {
	if x.keycode = C.xa_free_keycode(x.d); x.keycode == 0 {
		return 0
	}
	C.xa_set_key(x.d, x.keycode, C.ulong(x11Keysym(codepoint)))
	if x.caps = C.xa_caps(x.d) != 0; x.caps { // Caps Lock would make é an É
		C.xa_set_caps(x.d, 0)
	}
	if C.xa_has_failed(x.d) != 0 {
		return 0
	}
	return int(x.keycode) - 8
}

func (x *x11Display) giveBack() {
	if x.keycode != 0 {
		C.xa_set_key(x.d, x.keycode, C.NoSymbol)
	}
	if x.caps {
		C.xa_set_caps(x.d, 1)
	}
	C.xa_close(x.d)
}

func x11Keysym(codepoint int) uint {
	if codepoint < 0x100 {
		return uint(codepoint) //nolint:gosec // G115: a character
	}
	return 0x01000000 | uint(codepoint) //nolint:gosec // G115: a character
}

// Variables so tests can fake them.
var (
	openX11Keymap = func() x11Keymap { return connectX11(uinputName) }
	x11KeyFor     = findX11Key
	x11KeyHold    = 30 * time.Millisecond // a busy app reads the key late, and must still find the character
	x11KeyAfter   = 50 * time.Millisecond
)

// openX11 returns nil unless a real X server reads the keyboard called device: XWayland does not.
func openX11(device string) (d *C.Display, id C.int) {
	if d = C.xa_open(); d == nil {
		return nil, 0
	}
	name := C.CString(device)
	defer C.free(unsafe.Pointer(name))
	if C.xa_is_xwayland(d) == 0 {
		id = C.xa_reads_device(d, name)
	}
	if id == 0 {
		C.xa_close(d)
		return nil, 0
	}
	return d, id
}

func connectX11(device string) x11Keymap {
	d, _ := openX11(device)
	if d == nil {
		return nil
	}
	return &x11Display{d: d}
}

func onX11() bool {
	return os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("DISPLAY") != ""
}

// findX11Key returns the key that types char on the keyboard called device, or usual if it can't tell.
func findX11Key(device string, char rune, usual int) int {
	d, id := openX11(device)
	if d == nil {
		return usual
	}
	defer C.xa_close(d)
	key := C.xa_key_for(d, id, C.ulong(char), C.int(usual+8))
	if key == 0 || C.xa_has_failed(d) != 0 {
		return usual
	}
	return int(key) - 8
}

// usesInputMethod reports IBus, Fcitx or another input method: they get the keys first, and what they make of a
// borrowed key is unknown.
func usesInputMethod() bool {
	if _, im, _ := strings.Cut(os.Getenv("XMODIFIERS"), "@im="); im != "" && im != "none" {
		return true
	}
	return slices.ContainsFunc(procComms(), func(comm string) bool {
		return comm == "ibus-daemon" || strings.HasPrefix(comm, "fcitx")
	})
}

// typeX11 types through a spare key of the X keyboard map, which holds the character for a moment.
func (inj *Injector) typeX11(codepoint int) bool {
	if !onX11() || usesInputMethod() {
		return false
	}
	keys := openX11Keymap()
	if keys == nil {
		return false
	}
	defer keys.giveBack()
	key := keys.borrow(codepoint)
	if key == 0 {
		return false
	}
	inj.HoldKey(key)
	time.Sleep(x11KeyHold)
	inj.ReleaseKey(key)
	time.Sleep(x11KeyAfter)
	return true
}
