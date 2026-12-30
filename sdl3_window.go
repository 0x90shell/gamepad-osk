package main

// SDL bindings for the settings window: a centered window of a fixed size, waiting
// for events, a wake event other goroutines can push, the usable display area

/*
#include <SDL3/SDL.h>
#include <stdlib.h>

static SDL_Window* osk_create_normal_window(const char *title, int w, int h, bool borderless, bool resizable) {
    SDL_PropertiesID props = SDL_CreateProperties();
    if (!props) return NULL;
    SDL_SetStringProperty(props, SDL_PROP_WINDOW_CREATE_TITLE_STRING, title);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_X_NUMBER, SDL_WINDOWPOS_CENTERED);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_Y_NUMBER, SDL_WINDOWPOS_CENTERED);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_WIDTH_NUMBER, w);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_HEIGHT_NUMBER, h);
    SDL_SetBooleanProperty(props, SDL_PROP_WINDOW_CREATE_BORDERLESS_BOOLEAN, borderless);
    SDL_SetBooleanProperty(props, SDL_PROP_WINDOW_CREATE_RESIZABLE_BOOLEAN, resizable);
    SDL_Window *win = SDL_CreateWindowWithProperties(props);
    SDL_DestroyProperties(props);
    return win;
}

typedef struct {
    Uint32 type;
    Uint32 key;
} osk_event;

static void osk_fill(SDL_Event *e, osk_event *out) {
    out->type = e->type;
    out->key = 0;
    if (e->type == SDL_EVENT_KEY_DOWN) {
        out->key = e->key.key;
    }
}

static bool osk_wait_event(osk_event *out, Sint32 ms) {
    SDL_Event e;
    if (!SDL_WaitEventTimeout(&e, ms)) return false;
    osk_fill(&e, out);
    return true;
}

static bool osk_poll_event(osk_event *out) {
    SDL_Event e;
    if (!SDL_PollEvent(&e)) return false;
    osk_fill(&e, out);
    return true;
}

static Uint32 osk_wake_type;

static Uint32 osk_register_wake(void) {
    osk_wake_type = SDL_RegisterEvents(1);
    return osk_wake_type;
}

static bool osk_push_wake(void) {
    SDL_Event e;
    SDL_zero(e);
    e.type = osk_wake_type;
    return SDL_PushEvent(&e);
}

static bool osk_push_quit(void) {
    SDL_Event e;
    SDL_zero(e);
    e.type = SDL_EVENT_QUIT;
    return SDL_PushEvent(&e);
}
*/
import "C"
import (
	"fmt"
	"unsafe"
)

// SDL event types the settings window reads
const (
	sdlEventQuit           = uint32(C.SDL_EVENT_QUIT)
	sdlEventKeyDown        = uint32(C.SDL_EVENT_KEY_DOWN)
	sdlEventCloseRequested = uint32(C.SDL_EVENT_WINDOW_CLOSE_REQUESTED)
	sdlEventFocusGained    = uint32(C.SDL_EVENT_WINDOW_FOCUS_GAINED)
	sdlEventFocusLost      = uint32(C.SDL_EVENT_WINDOW_FOCUS_LOST)
	sdlEventMouseDown      = uint32(C.SDL_EVENT_MOUSE_BUTTON_DOWN)
	sdlEventExposed        = uint32(C.SDL_EVENT_WINDOW_EXPOSED)
	sdlEventResized        = uint32(C.SDL_EVENT_WINDOW_PIXEL_SIZE_CHANGED)
)

// sdlEvent is the part of an SDL event the settings window uses
type sdlEvent struct {
	Type uint32
	Key  uint32
}

func toEvent(e C.osk_event) sdlEvent {
	return sdlEvent{Type: uint32(e._type), Key: uint32(e.key)}
}

// SDL3WaitEvent blocks until an event comes; with tick a second at most, for
// a layer surface: the compositor closing it is no SDL event
func SDL3WaitEvent(tick bool) (sdlEvent, bool) {
	ms := C.Sint32(-1)
	if tick {
		ms = 1000
	}
	var e C.osk_event
	if !C.osk_wait_event(&e, ms) {
		return sdlEvent{}, false
	}
	return toEvent(e), true
}

// SDL3PollEventFull returns a waiting event, if any
func SDL3PollEventFull() (sdlEvent, bool) {
	var e C.osk_event
	if !C.osk_poll_event(&e) {
		return sdlEvent{}, false
	}
	return toEvent(e), true
}

// SDL3RegisterWake registers the wake event; 0 on failure
func SDL3RegisterWake() uint32 { return uint32(C.osk_register_wake()) }

// SDL3PushWake wakes SDL3WaitEvent from any thread
func SDL3PushWake() bool { return bool(C.osk_push_wake()) }

// SDL3PushQuit asks the main loop to end, from any thread
func SDL3PushQuit() bool { return bool(C.osk_push_quit()) }

// settingsWindowFlags: like the keyboard, no title bar and not resizable, so the
// compositor has nothing to maximize or tile. For the normal window only: an
// overlay is out of the window manager's hands
func settingsWindowFlags() (borderless, resizable bool) { return true, false }

// SDL3CreateNormalWindow makes a centered window with settingsWindowFlags
func SDL3CreateNormalWindow(title string, w, h int32) (*Window, error) {
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	borderless, resizable := settingsWindowFlags()
	win := C.osk_create_normal_window(ct, C.int(w), C.int(h), C.bool(borderless), C.bool(resizable))
	if win == nil {
		return nil, fmt.Errorf("SDL_CreateWindowWithProperties: %s", C.GoString(C.SDL_GetError()))
	}
	return &Window{ptr: unsafe.Pointer(win)}, nil
}

// SDL3GetDisplayUsableBounds is the display's area less panels and docks
func SDL3GetDisplayUsableBounds(id uint32) (MonitorRect, bool) {
	var r C.SDL_Rect
	if !C.SDL_GetDisplayUsableBounds(C.SDL_DisplayID(id), &r) {
		return MonitorRect{}, false
	}
	return MonitorRect{X: int32(r.x), Y: int32(r.y), W: int32(r.w), H: int32(r.h)}, true
}
