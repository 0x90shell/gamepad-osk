package main

/*
#cgo pkg-config: x11
#include <X11/Xlibint.h>
#include <X11/Xatom.h>
#include <X11/XKBlib.h>

// For tests only (cgo cannot be used in _test.go files): a fake desktop on
// Xvfb. Windows live as long as this connection.
static Display *tdpy = NULL;

static Display *tdisplay(void) {
    if (!tdpy) tdpy = XOpenDisplay(NULL);
    return tdpy;
}

static unsigned long test_window(unsigned long parent, int x, int y, int w, int h) {
    Display *d = tdisplay();
    if (!d) return 0;
    Window p = parent ? (Window)parent : DefaultRootWindow(d);
    Window win = XCreateSimpleWindow(d, p, x, y, (unsigned)w, (unsigned)h, 0, 0, 0);
    XMapWindow(d, win);
    XSync(d, False);
    return win;
}

static void test_fullscreen(unsigned long win) {
    Display *d = tdisplay();
    Atom state = XInternAtom(d, "_NET_WM_STATE", False);
    Atom fs = XInternAtom(d, "_NET_WM_STATE_FULLSCREEN", False);
    XChangeProperty(d, (Window)win, state, XA_ATOM, 32, PropModeReplace, (unsigned char *)&fs, 1);
    XSync(d, False);
}

static void test_focus(unsigned long win) {
    Display *d = tdisplay();
    XSetInputFocus(d, (Window)win, RevertToPointerRoot, CurrentTime);
    XSync(d, False);
}

static unsigned long test_focused(void) {
    Display *d = tdisplay();
    Window w; int revert;
    XGetInputFocus(d, &w, &revert);
    return w;
}

// An XIQueryDevice for a device that does not exist, sent raw (the app does
// not link libXi): the server answers XInput's BadDevice, as for a device that
// vanished before SDL asked. Returns 0 once the error was handled, -1 without
// a display, -2 without XInput.
typedef struct {
    CARD8 reqType;
    CARD8 xiReqType;
    CARD16 length;
    CARD16 deviceid;
    CARD16 pad;
} test_query_req;

static int test_query_missing_device(void) {
    Display *dpy = tdisplay();
    if (!dpy) return -1;
    int opcode, event, error;
    if (!XQueryExtension(dpy, "XInputExtension", &opcode, &event, &error)) return -2;
    LockDisplay(dpy);
    test_query_req *req = (test_query_req *)_XGetRequest(dpy, (CARD8)opcode, sizeof(test_query_req));
    req->xiReqType = 48; // XIQueryDevice
    req->deviceid = 250; // no such device
    req->pad = 0;
    UnlockDisplay(dpy);
    SyncHandle();
    XSync(dpy, False);
    return 0;
}

// The EWMH atoms a window manager would have made (the app only looks them up).
static void test_atoms(void) {
    Display *d = tdisplay();
    XInternAtom(d, "_NET_WM_STATE", False);
    XInternAtom(d, "_NET_WM_STATE_FULLSCREEN", False);
    XInternAtom(d, "_NET_ACTIVE_WINDOW", False);
    XSync(d, False);
}

static void test_map(unsigned long win) {
    Display *d = tdisplay();
    XMapWindow(d, (Window)win);
    XSync(d, False);
}

static void test_unmap(unsigned long win) {
    Display *d = tdisplay();
    XUnmapWindow(d, (Window)win);
    XSync(d, False);
}

static void test_destroy(unsigned long win) {
    Display *d = tdisplay();
    XDestroyWindow(d, (Window)win);
    XSync(d, False);
}

// Act as the window manager: receive the requests clients send to the root.
static void test_watch_root(void) {
    Display *d = tdisplay();
    XSelectInput(d, DefaultRootWindow(d), SubstructureRedirectMask | SubstructureNotifyMask);
    XSync(d, False);
}

// 1 if a _NET_ACTIVE_WINDOW request for win arrived since the last call.
static int test_saw_activate(unsigned long win) {
    Display *d = tdisplay();
    Atom active = XInternAtom(d, "_NET_ACTIVE_WINDOW", False);
    int seen = 0;
    XSync(d, False);
    while (XPending(d)) {
        XEvent ev;
        XNextEvent(d, &ev);
        if (ev.type == ClientMessage && ev.xclient.message_type == active && ev.xclient.window == (Window)win) seen = 1;
    }
    return seen;
}

static void test_move_pointer(int x, int y) {
    Display *d = tdisplay();
    XWarpPointer(d, None, DefaultRootWindow(d), 0, 0, 0, 0, x, y);
    XSync(d, False);
}

static void test_pointer(int *x, int *y) {
    Display *d = tdisplay();
    Window r, c; int wx, wy; unsigned int m;
    XQueryPointer(d, DefaultRootWindow(d), &r, &c, x, y, &wx, &wy, &m);
}

static unsigned long test_keysym(int keycode, int shift) {
    return XkbKeycodeToKeysym(tdisplay(), (KeyCode)keycode, 0, shift);
}

static int test_keysyms_changed(void) { // refreshes this connection's keyboard map
    Display *d = tdisplay();
    XEvent ev;
    XSync(d, False);
    int n = 0;
    while (XCheckTypedEvent(d, MappingNotify, &ev)) { XRefreshKeyboardMapping(&ev.xmapping); n++; }
    return n;
}

static void test_fill_keycodes(void) { // every key gets a character
    Display *d = tdisplay();
    int min, max;
    XDisplayKeycodes(d, &min, &max);
    KeySym sym = 0x61;
    for (int kc = min; kc <= max; kc++)
        if (XkbKeycodeToKeysym(d, (KeyCode)kc, 0, 0) == NoSymbol) XChangeKeyboardMapping(d, kc, 1, &sym, 1);
    XSync(d, False);
}

static void test_set_caps(int on) {
    XkbLockModifiers(tdisplay(), XkbUseCoreKbd, LockMask, on ? LockMask : 0);
    XSync(tdisplay(), False);
}

static void test_set_key(int keycode, unsigned long sym) {
    KeySym s = sym;
    XChangeKeyboardMapping(tdisplay(), keycode, 1, &s, 1);
    XSync(tdisplay(), False);
}

static void test_set_group(int group) {
    XkbLockGroup(tdisplay(), XkbUseCoreKbd, (unsigned)group);
    XSync(tdisplay(), False);
}

static int test_caps(void) {
    XkbStateRec state;
    XkbGetState(tdisplay(), XkbUseCoreKbd, &state);
    return (state.locked_mods & LockMask) != 0;
}
// A key code that X refuses, on the connection d
static void test_x_error(Display *d) {
    KeySym sym = 'a';
    XChangeKeyboardMapping(d, 1, 1, &sym, 1);
}
static void *test_error_handler(void) {
    XErrorHandler h = XSetErrorHandler(NULL);
    XSetErrorHandler(h);
    return (void *)h;
}
*/
import "C"

import "unsafe"

// Test hooks: a fake desktop on Xvfb.

func testWindow(parent uint64, x, y, w, h int) uint64 {
	return uint64(C.test_window(C.ulong(parent), C.int(x), C.int(y), C.int(w), C.int(h)))
}

func testFullscreen(win uint64)       { C.test_fullscreen(C.ulong(win)) }
func testFocus(win uint64)            { C.test_focus(C.ulong(win)) }
func testFocused() uint64             { return uint64(C.test_focused()) }
func testDestroy(win uint64)          { C.test_destroy(C.ulong(win)) }
func testUnmap(win uint64)            { C.test_unmap(C.ulong(win)) }
func testWindowMap(win uint64)        { C.test_map(C.ulong(win)) }
func testAtoms()                      { C.test_atoms() }
func testQueryMissingDevice() int     { return int(C.test_query_missing_device()) }
func testWatchRoot()                  { C.test_watch_root() }
func testSawActivate(win uint64) bool { return C.test_saw_activate(C.ulong(win)) != 0 }
func testMovePointer(x, y int)        { C.test_move_pointer(C.int(x), C.int(y)) }

func testPointer() (x, y int) {
	var cx, cy C.int
	C.test_pointer(&cx, &cy)
	return int(cx), int(cy)
}

// The characters a key gives alone and with Shift
func testKeysyms(keycode int) (plain, shifted uint) {
	C.test_keysyms_changed()
	return uint(C.test_keysym(C.int(keycode), 0)), uint(C.test_keysym(C.int(keycode), 1))
}
func testFillKeycodes()                { C.test_fill_keycodes() }
func testSetCaps(on int)               { C.test_set_caps(C.int(on)) }
func testSetKey(keycode int, sym uint) { C.test_set_key(C.int(keycode), C.ulong(sym)) }
func testSetGroup(g int)               { C.test_set_group(C.int(g)) }
func testCaps() bool                   { return C.test_caps() != 0 }

func testXError(keys x11Keymap)        { C.test_x_error(keys.(*x11Display).d) }
func testErrorHandler() unsafe.Pointer { return C.test_error_handler() }
