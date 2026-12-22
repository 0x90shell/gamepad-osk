package main

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <fcntl.h>
#include <poll.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

// KWin 6.8 and later type text for a client of its EIS socket (libei), which
// D-Bus hands out without a prompt. Both libraries are loaded at run time, so
// the app neither needs them to build nor to start. Values are libei's ABI.
enum { CAP_TEXT = 1 << 6 };
enum { EV_DISCONNECT = 2, EV_SEAT_ADDED = 3, EV_DEVICE_ADDED = 5, EV_DEVICE_REMOVED = 6,
       EV_DEVICE_PAUSED = 7, EV_DEVICE_RESUMED = 8, EV_PONG = 90 };

#define KWIN_CALL_MS 500
#define KWIN_READY_MS 300
#define KWIN_SENT_MS 300

static int (*bus_open_user)(void **);
static int (*bus_set_timeout)(void *, uint64_t);
static int (*bus_call)(void *, const char *, const char *, const char *, const char *, void *, void **, const char *, ...);
static int (*bus_read)(void *, const char *, ...);
static void *(*bus_message_unref)(void *);
static void *(*bus_close_unref)(void *);

static void *(*ei_new)(void *);
static void (*ei_name)(void *, const char *);
static int (*ei_setup_fd)(void *, int);
static int (*ei_fd)(void *);
static void (*ei_dispatch_)(void *);
static void *(*ei_event)(void *);
static int (*ei_event_type)(void *);
static void *(*ei_event_seat)(void *);
static void *(*ei_event_device)(void *);
static void *(*ei_event_free)(void *);
static _Bool (*ei_seat_has)(void *, int);
static void (*ei_seat_bind)(void *, ...);
static _Bool (*ei_device_has)(void *, int);
static void (*ei_start)(void *, uint32_t);
static void (*ei_text)(void *, const char *);
static void (*ei_frame)(void *, uint64_t);
static void (*ei_stop)(void *);
static uint64_t (*ei_clock)(void *);
static void *(*ei_ping_new)(void *);
static void (*ei_ping_send)(void *);
static void *(*ei_ping_free)(void *);
static void *(*ei_free)(void *);

static int load_symbols(void) {
    static int state = 0; // 1 loaded, -1 missing
    if (state) return state > 0;
    state = -1;
    void *bus = dlopen("libsystemd.so.0", RTLD_NOW | RTLD_LOCAL);
    if (!bus) bus = dlopen("libelogind.so.0", RTLD_NOW | RTLD_LOCAL);
    void *ei = dlopen("libei.so.1", RTLD_NOW | RTLD_LOCAL);
    if (!bus || !ei) return 0;
    struct { void *lib; const char *name; void *fn; } syms[] = {
        {bus, "sd_bus_open_user", &bus_open_user},
        {bus, "sd_bus_set_method_call_timeout", &bus_set_timeout},
        {bus, "sd_bus_call_method", &bus_call},
        {bus, "sd_bus_message_read", &bus_read},
        {bus, "sd_bus_message_unref", &bus_message_unref},
        {bus, "sd_bus_close_unref", &bus_close_unref},
        {ei, "ei_new_sender", &ei_new},
        {ei, "ei_configure_name", &ei_name},
        {ei, "ei_setup_backend_fd", &ei_setup_fd},
        {ei, "ei_get_fd", &ei_fd},
        {ei, "ei_dispatch", &ei_dispatch_},
        {ei, "ei_get_event", &ei_event},
        {ei, "ei_event_get_type", &ei_event_type},
        {ei, "ei_event_get_seat", &ei_event_seat},
        {ei, "ei_event_get_device", &ei_event_device},
        {ei, "ei_event_unref", &ei_event_free},
        {ei, "ei_seat_has_capability", &ei_seat_has},
        {ei, "ei_seat_bind_capabilities", &ei_seat_bind},
        {ei, "ei_device_has_capability", &ei_device_has},
        {ei, "ei_device_start_emulating", &ei_start},
        {ei, "ei_device_text_utf8", &ei_text}, // libei 1.6
        {ei, "ei_device_frame", &ei_frame},
        {ei, "ei_device_stop_emulating", &ei_stop},
        {ei, "ei_now", &ei_clock},
        {ei, "ei_new_ping", &ei_ping_new},
        {ei, "ei_ping", &ei_ping_send},
        {ei, "ei_ping_unref", &ei_ping_free},
        {ei, "ei_unref", &ei_free},
    };
    for (size_t i = 0; i < sizeof syms / sizeof *syms; i++) {
        void *p = dlsym(syms[i].lib, syms[i].name);
        if (!p) return 0;
        memcpy(syms[i].fn, &p, sizeof p);
    }
    state = 1;
    return 1;
}

typedef struct {
    void *bus, *ei;
    void *device; // the text device, only compared and used while it is there
    int ready, gone, pong;
} kwin_text;

static int64_t now_ms(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (int64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static void take_events(kwin_text *k) {
    void *e;
    ei_dispatch_(k->ei);
    while ((e = ei_event(k->ei))) {
        void *dev = ei_event_device(e);
        switch (ei_event_type(e)) {
        case EV_DISCONNECT: k->gone = 1; break;
        case EV_SEAT_ADDED:
            if (ei_seat_has(ei_event_seat(e), CAP_TEXT)) ei_seat_bind(ei_event_seat(e), CAP_TEXT, NULL);
            else k->gone = 1; // an older KWin: keys only
            break;
        case EV_DEVICE_ADDED: if (!k->device && ei_device_has(dev, CAP_TEXT)) k->device = dev; break;
        case EV_DEVICE_REMOVED: if (dev == k->device) k->gone = 1; break;
        case EV_DEVICE_PAUSED: if (dev == k->device) k->ready = 0; break;
        case EV_DEVICE_RESUMED: if (dev == k->device) k->ready = 1; break;
        case EV_PONG: k->pong = 1; break;
        }
        ei_event_free(e);
    }
}

// wait_for takes events until *flag, the end of the connection or the timeout.
static int wait_for(kwin_text *k, const int *flag, int ms) {
    int64_t end = now_ms() + ms;
    while (!*flag && !k->gone) {
        int left = (int)(end - now_ms());
        if (left <= 0) break;
        struct pollfd p = {ei_fd(k->ei), POLLIN, 0};
        if (poll(&p, 1, left) > 0) take_events(k);
    }
    return *flag && !k->gone;
}

static void kwin_text_close(kwin_text *k) {
    if (!k) return;
    if (k->ei) ei_free(k->ei);
    if (k->bus) bus_close_unref(k->bus);
    free(k);
}

// kwin_text_open returns a connection that is ready to type, or NULL.
static kwin_text *kwin_text_open(void) {
    if (!load_symbols()) return NULL;
    kwin_text *k = calloc(1, sizeof *k);
    if (!k) return NULL;
    void *reply = NULL;
    int fd = -1, cookie;
    if (bus_open_user(&k->bus) < 0) { k->bus = NULL; goto fail; }
    bus_set_timeout(k->bus, KWIN_CALL_MS * 1000);
    if (bus_call(k->bus, "org.kde.KWin", "/org/kde/KWin/EIS/RemoteDesktop", "org.kde.KWin.EIS.RemoteDesktop",
                 "connectToEIS", NULL, &reply, "i", 1) < 0) goto fail; // 1: keyboard
    if (bus_read(reply, "hi", &fd, &cookie) >= 0) fd = fcntl(fd, F_DUPFD_CLOEXEC, 3); // the reply owns its own
    else fd = -1;
    bus_message_unref(reply);
    if (fd < 0) goto fail;
    if (!(k->ei = ei_new(NULL))) { close(fd); goto fail; }
    ei_name(k->ei, "gamepad-osk");
    if (ei_setup_fd(k->ei, fd) != 0 || !wait_for(k, &k->ready, KWIN_READY_MS)) goto fail;
    return k;
fail:
    kwin_text_close(k);
    return NULL;
}

// kwin_text_send returns 0 only if it sent nothing. It waits until KWin has taken
// the text: closing the connection earlier could drop it.
static int kwin_text_send(kwin_text *k, const char *utf8) {
    take_events(k);
    if (!k->ready || k->gone) return 0;
    ei_start(k->device, 1);
    ei_text(k->device, utf8);
    ei_frame(k->device, ei_clock(k->ei));
    ei_stop(k->device);
    void *ping = ei_ping_new(k->ei);
    if (ping) {
        ei_ping_send(ping);
        wait_for(k, &k->pong, KWIN_SENT_MS);
        ei_ping_free(ping);
    }
    return 1;
}
*/
import "C"

import "unsafe"

// textConn types text into the focused window.
type textConn interface {
	send(text string) bool // false: it sent nothing
	close()
}

type kwinText struct{ c *C.kwin_text }

func (k kwinText) send(text string) bool {
	s := C.CString(text)
	defer C.free(unsafe.Pointer(s))
	return C.kwin_text_send(k.c, s) != 0
}

func (k kwinText) close() { C.kwin_text_close(k.c) }

// Variables so tests can fake them.
var (
	openKWinText = func() textConn {
		if c := C.kwin_text_open(); c != nil {
			return kwinText{c}
		}
		return nil
	}
	waylandFocused = readWaylandFocused
)

// typeKWin types through KWin. The text reaches Wayland windows only, and KWin does not report a loss, so any
// doubt about the focused window leaves the accent to the codes.
func typeKWin(codepoint int) bool {
	conn := openKWinText()
	if conn == nil {
		return false
	}
	defer conn.close()
	if !waylandFocused() {
		return false
	}
	return conn.send(string(rune(codepoint)))
}
