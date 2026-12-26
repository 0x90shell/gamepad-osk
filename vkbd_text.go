package main

/*
#cgo pkg-config: wayland-client
#define _GNU_SOURCE // memfd_create
#include <poll.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>
#include <wayland-client.h>
#include "virtual-keyboard-v1-client.h"

#define VK_WAIT_MS 300
#define VK_HOLD_MS 20

typedef struct {
    struct wl_seat *seat;
    struct zwp_virtual_keyboard_manager_v1 *manager;
    uint32_t caps;
} vk_globals;

static void vk_capabilities(void *data, struct wl_seat *s, uint32_t caps) { (void)s; ((vk_globals *)data)->caps = caps; }

static const struct wl_seat_listener vk_seat = {.capabilities = vk_capabilities};

static void vk_global(void *data, struct wl_registry *r, uint32_t name, const char *interface, uint32_t version) {
    vk_globals *g = data;
    (void)version;
    if (!g->seat && strcmp(interface, wl_seat_interface.name) == 0) {
        g->seat = wl_registry_bind(r, name, &wl_seat_interface, 1);
        wl_seat_add_listener(g->seat, &vk_seat, g);
    } else if (!g->manager && strcmp(interface, zwp_virtual_keyboard_manager_v1_interface.name) == 0)
        g->manager = wl_registry_bind(r, name, &zwp_virtual_keyboard_manager_v1_interface, 1);
}

static void vk_global_remove(void *data, struct wl_registry *r, uint32_t name) { (void)data; (void)r; (void)name; }

static const struct wl_registry_listener vk_registry = {.global = vk_global, .global_remove = vk_global_remove};

static void vk_synced(void *data, struct wl_callback *cb, uint32_t t) { (void)cb; (void)t; *(int *)data = 1; }

static const struct wl_callback_listener vk_sync_listener = {.done = vk_synced};

static int64_t vk_now_ms(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (int64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static void vk_sleep_ms(int ms) {
    struct timespec t = {0, ms * 1000000L};
    nanosleep(&t, NULL);
}

// vk_sync_until is wl_display_roundtrip with a time limit. It returns 0 on a timeout or a protocol error.
static int vk_sync_until(struct wl_display *d, int64_t end) {
    int done = 0;
    struct wl_callback *cb = wl_display_sync(d);
    wl_callback_add_listener(cb, &vk_sync_listener, &done);
    while (!done && !wl_display_get_error(d)) {
        if (wl_display_prepare_read(d) != 0) {
            wl_display_dispatch_pending(d);
            continue;
        }
        wl_display_flush(d);
        int left = (int)(end - vk_now_ms());
        struct pollfd p = {wl_display_get_fd(d), POLLIN, 0};
        if (left <= 0) {
            wl_display_cancel_read(d);
            break;
        }
        if (poll(&p, 1, left) > 0) wl_display_read_events(d);
        else wl_display_cancel_read(d);
        wl_display_dispatch_pending(d);
    }
    wl_callback_destroy(cb);
    return done && !wl_display_get_error(d);
}

static int vk_sync(struct wl_display *d) { return vk_sync_until(d, vk_now_ms() + VK_WAIT_MS); }

static int vk_send_keymap(struct zwp_virtual_keyboard_v1 *k, const char *keymap) {
    size_t size = strlen(keymap) + 1;
    int fd = memfd_create("gamepad-osk-keymap", MFD_CLOEXEC);
    if (fd < 0) return 0;
    int ok = write(fd, keymap, size) == (ssize_t)size;
    if (ok) zwp_virtual_keyboard_v1_keymap(k, WL_KEYBOARD_KEYMAP_FORMAT_XKB_V1, fd, (uint32_t)size); // dups the fd
    close(fd);
    return ok;
}

// vk_type presses one key of keymap. It returns 0 only if it sent no key.
static int vk_type(const char *keymap, uint32_t key) {
    struct wl_display *d = wl_display_connect(NULL);
    if (!d) return 0;
    int sent = 0;
    vk_globals g = {0};
    struct wl_registry *r = wl_display_get_registry(d);
    wl_registry_add_listener(r, &vk_registry, &g);
    if (!vk_sync(d) || !g.seat || !g.manager) goto out;
    struct zwp_virtual_keyboard_v1 *k = zwp_virtual_keyboard_manager_v1_create_virtual_keyboard(g.manager, g.seat);
    if (vk_send_keymap(k, keymap) && vk_sync(d)) {
        // X11 windows look the key up after they get it, so the keyboard stays a little longer
        zwp_virtual_keyboard_v1_key(k, (uint32_t)vk_now_ms(), key, WL_KEYBOARD_KEY_STATE_PRESSED);
        wl_display_flush(d);
        sent = 1;
        vk_sleep_ms(VK_HOLD_MS);
        zwp_virtual_keyboard_v1_key(k, (uint32_t)vk_now_ms(), key, WL_KEYBOARD_KEY_STATE_RELEASED);
        vk_sync(d);
        vk_sleep_ms(VK_HOLD_MS);
    }
    zwp_virtual_keyboard_v1_destroy(k);
    vk_sync(d);
out:
    if (g.manager) zwp_virtual_keyboard_manager_v1_destroy(g.manager);
    if (g.seat) wl_seat_destroy(g.seat);
    wl_registry_destroy(r);
    wl_display_disconnect(d);
    return sent;
}

// vk_keymap keeps a copy of the newest keymap in *data.
static void vk_keymap(void *data, struct wl_keyboard *k, uint32_t format, int fd, uint32_t size) {
    char **text = data;
    (void)k;
    void *p = format == WL_KEYBOARD_KEYMAP_FORMAT_XKB_V1 && size ? mmap(NULL, size, PROT_READ, MAP_PRIVATE, fd, 0) : MAP_FAILED;
    close(fd);
    free(*text);
    *text = p == MAP_FAILED ? NULL : strndup(p, size);
    if (p != MAP_FAILED) munmap(p, size);
}

// These only come with the focus, which this connection never has.
static void vk_enter(void *data, struct wl_keyboard *k, uint32_t n, struct wl_surface *s, struct wl_array *keys) {
    (void)data; (void)k; (void)n; (void)s; (void)keys;
}
static void vk_leave(void *data, struct wl_keyboard *k, uint32_t n, struct wl_surface *s) { (void)data; (void)k; (void)n; (void)s; }
static void vk_key(void *data, struct wl_keyboard *k, uint32_t n, uint32_t t, uint32_t key, uint32_t state) {
    (void)data; (void)k; (void)n; (void)t; (void)key; (void)state;
}
static void vk_mods(void *data, struct wl_keyboard *k, uint32_t n, uint32_t down, uint32_t latched, uint32_t locked, uint32_t group) {
    (void)data; (void)k; (void)n; (void)down; (void)latched; (void)locked; (void)group;
}

static const struct wl_keyboard_listener vk_keyboard = {
    .keymap = vk_keymap, .enter = vk_enter, .leave = vk_leave, .key = vk_key, .modifiers = vk_mods};

// vk_read_keymap returns the seat's keymap as text, which the caller frees, or NULL.
static char *vk_read_keymap(void) {
    struct wl_display *d = wl_display_connect(NULL);
    if (!d) return NULL;
    char *text = NULL;
    int64_t end = vk_now_ms() + VK_WAIT_MS; // Ctrl is down all this time
    vk_globals g = {0};
    struct wl_registry *r = wl_display_get_registry(d);
    wl_registry_add_listener(r, &vk_registry, &g);
    if (vk_sync_until(d, end) && g.seat && vk_sync_until(d, end) && (g.caps & WL_SEAT_CAPABILITY_KEYBOARD)) {
        struct wl_keyboard *k = wl_seat_get_keyboard(g.seat);
        wl_keyboard_add_listener(k, &vk_keyboard, &text);
        vk_sync_until(d, end);
        wl_keyboard_destroy(k);
    }
    if (g.manager) zwp_virtual_keyboard_manager_v1_destroy(g.manager);
    if (g.seat) wl_seat_destroy(g.seat);
    wl_registry_destroy(r);
    wl_display_disconnect(d);
    return text;
}
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"
)

// The accent sits on F13, which games that read key codes leave alone.
const accentKey = 183

// accentKeymap is a US layout with the character on F13. XWayland ignores a keymap without modifier keys and
// goes on with the old one, so this is a whole layout.
func accentKeymap(codepoint int) string {
	return fmt.Sprintf(`xkb_keymap {
xkb_keycodes "accent" { include "evdev+aliases(qwerty)" };
xkb_types "accent" { include "complete" };
xkb_compat "accent" { include "complete" };
xkb_symbols "accent" { include "pc+us+inet(evdev)"
key <FK13> { type="ONE_LEVEL", [ U%04X ] };
};
};
`, codepoint)
}

// Variable so tests can fake it.
var pressVirtualKey = func(keymap string, key int) bool {
	s := C.CString(keymap)
	defer C.free(unsafe.Pointer(s))
	return C.vk_type(s, C.uint32_t(key)) != 0 //nolint:gosec // G115: a constant
}

// typeVirtualKeyboard types through the compositor's virtual keyboard, which Sway, labwc, niri and others offer.
func typeVirtualKeyboard(codepoint int) bool {
	if os.Getenv("WAYLAND_DISPLAY") == "" { // libwayland would try wayland-0, maybe another session's
		return false
	}
	return pressVirtualKey(accentKeymap(codepoint), accentKey)
}

// waylandKeymap returns the desktop's keymap as XKB text, empty if it can't tell. Variable so tests can fake it.
var waylandKeymap = func() string {
	s := C.vk_read_keymap()
	if s == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(s))
	return C.GoString(s)
}
