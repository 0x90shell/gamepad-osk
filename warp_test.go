package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Runs body in a child on its own Xvfb, 1600x600 (the right half is monitor 2).
// A child, since an Xlib error can end the process.
func x11Child(t *testing.T, name string, body func(t *testing.T)) {
	t.Helper()
	if os.Getenv("OSK_X11_CHILD") == name {
		hasX11 = true
		body(t)
		return
	}
	display := startXvfb(t, "1600x600x24")
	cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.v") //nolint:gosec,noctx // the test binary itself
	cmd.Env = append(os.Environ(), "OSK_X11_CHILD="+name, "DISPLAY="+display)
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: "+name) { // no match is no error
		t.Fatalf("%v\n%s", err, out)
	}
}

// A focused, active window, as after a click.
func game(parent uint64, x, y, w, h int, fullscreen bool) uint64 {
	testAtoms()
	win := testWindow(parent, x, y, w, h)
	if fullscreen {
		testFullscreen(win)
	}
	testFocus(win)
	setRootWindowsForTest("_NET_ACTIVE_WINDOW", win)
	return win
}

func pointerAt(t *testing.T, x, y int, why string) {
	t.Helper()
	if px, py := testPointer(); px != x || py != y {
		t.Errorf("%s: pointer at %d,%d, want %d,%d", why, px, py, x, y)
	}
}

// On hide the pointer returns to the middle of a fullscreen game if it was outside.
func TestWarpPointerIfOutside(t *testing.T) {
	x11Child(t, "TestWarpPointerIfOutside", func(t *testing.T) {
		game(0, 800, 100, 640, 480, true)
		SaveFocusedWindow()
		if !IsSavedWindowFullscreen() {
			t.Fatal("the fullscreen game does not read as fullscreen")
		}
		testMovePointer(100, 300) // the other monitor
		if !WarpPointerIfOutside() {
			t.Error("pointer on the other monitor: no warp")
		}
		pointerAt(t, 800+320, 100+240, "after the warp")
		testMovePointer(800+640-1, 100+480-1) // the game's last pixel
		if WarpPointerIfOutside() {
			t.Error("pointer on the game's last pixel: warped")
		}
		pointerAt(t, 800+640-1, 100+480-1, "pointer inside the game")
		testMovePointer(800+640, 300) // one past its right edge
		if !WarpPointerIfOutside() {
			t.Error("pointer one past the game's right edge: no warp")
		}

		game(0, 800, 100, 600, 400, false)
		SaveFocusedWindow()
		if IsSavedWindowFullscreen() {
			t.Error("a windowed game reads as fullscreen")
		}
	})
}

// A gone or unmapped saved window must not end the process.
func TestRestoreFocus(t *testing.T) {
	x11Child(t, "TestRestoreFocus", func(t *testing.T) {
		g := game(0, 800, 0, 800, 600, true)
		SaveFocusedWindow()
		other := testWindow(0, 0, 0, 800, 600)
		testFocus(other)
		RestoreFocus()
		if f := testFocused(); f != g {
			t.Errorf("focus on 0x%x after RestoreFocus, want the game 0x%x", f, g)
		}
		testFocus(g)
		SaveFocusedWindow()
		testFocus(other)
		testUnmap(g)
		RestoreFocus()
		testDestroy(g)
		RestoreFocus()
	})
}

// A framed game with focus on a window inside it still reads as fullscreen.
func TestWarpPointerFramedGame(t *testing.T) {
	x11Child(t, "TestWarpPointerFramedGame", func(t *testing.T) {
		frame := testWindow(0, 800, 100, 640, 480)
		client := game(frame, 0, 0, 640, 480, true)
		for _, focus := range []uint64{client, testWindow(client, 0, 0, 10, 10)} {
			testFocus(focus)
			SaveFocusedWindow()
			if !IsSavedWindowFullscreen() {
				t.Fatalf("focus 0x%x in the framed fullscreen game: not fullscreen", focus)
			}
			testMovePointer(100, 300)
			if !WarpPointerIfOutside() {
				t.Error("pointer on the other monitor: no warp")
			}
			pointerAt(t, 800+320, 100+240, "after the warp")
		}
	})
}

// No warp into another fullscreen window when the saved game is windowed.
func TestNoWarpForAnotherFullscreenWindow(t *testing.T) {
	x11Child(t, "TestNoWarpForAnotherFullscreenWindow", func(t *testing.T) {
		game(0, 0, 0, 600, 400, false)
		SaveFocusedWindow()
		video := testWindow(0, 800, 0, 800, 600)
		testFullscreen(video)
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", video)
		if IsSavedWindowFullscreen() {
			t.Error("the windowed game reads as fullscreen because another window is")
		}
	})
}

// Focus is on a separate helper top-level while the game is the active window, and the game still reads as fullscreen.
func TestFullscreenWithHelperFocus(t *testing.T) {
	x11Child(t, "TestFullscreenWithHelperFocus", func(t *testing.T) {
		game(0, 800, 0, 800, 600, true)
		testFocus(testWindow(0, 0, 0, 10, 10)) // the helper
		SaveFocusedWindow()
		if !IsSavedWindowFullscreen() {
			t.Error("the active fullscreen game is not found through its helper's focus")
		}
		testMovePointer(100, 300)
		WarpPointerIfOutside()
		pointerAt(t, 800+400, 300, "the warp goes to the game, not the helper")
	})
}

// A program launched after the keyboard keeps the focus on hide.
func TestNewProgramKeepsFocus(t *testing.T) {
	x11Child(t, "TestNewProgramKeepsFocus", func(t *testing.T) {
		terminal := game(0, 0, 0, 800, 600, false)
		setRootWindowsForTest("_NET_CLIENT_LIST", terminal)
		SaveFocusedWindow()
		launched := game(0, 800, 0, 800, 600, true)
		setRootWindowsForTest("_NET_CLIENT_LIST", terminal, launched)
		if !ActiveWindowIsNew() {
			t.Error("a game launched after the save does not read as new")
		}
	})
}

// A stray click on an open window is not a new program.
func TestStrayClickIsNotNew(t *testing.T) {
	x11Child(t, "TestStrayClickIsNotNew", func(t *testing.T) {
		g := game(0, 0, 0, 800, 600, true)
		other := testWindow(0, 800, 0, 800, 600)
		setRootWindowsForTest("_NET_CLIENT_LIST", g, other)
		SaveFocusedWindow()
		if ActiveWindowIsNew() {
			t.Error("the saved game reads as new")
		}
		testFocus(other)
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", other)
		if ActiveWindowIsNew() {
			t.Error("a window open at the save reads as new")
		}
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", 0)
		if ActiveWindowIsNew() {
			t.Error("no active window reads as new")
		}
	})
}

// Framed fullscreen game, pointer taken to monitor 2 by a click: it comes back.
func TestWarpAfterStrayClick(t *testing.T) {
	x11Child(t, "TestWarpAfterStrayClick", func(t *testing.T) {
		frame := testWindow(0, 0, 0, 800, 600)
		game(frame, 0, 0, 800, 600, true)
		SaveFocusedWindow()
		other := testWindow(0, 1000, 100, 400, 300)
		testFocus(other) // the click
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", other)
		testMovePointer(1200, 250)
		if !IsSavedWindowFullscreen() {
			t.Fatal("after a click elsewhere the framed fullscreen game does not read as fullscreen")
		}
		if !WarpPointerIfOutside() {
			t.Error("pointer on the clicked window: no warp")
		}
		pointerAt(t, 400, 300, "after the warp")
	})
}

// A minimized game is activated through the window manager.
func TestRestoreMinimizedGame(t *testing.T) {
	x11Child(t, "TestRestoreMinimizedGame", func(t *testing.T) {
		g := game(0, 0, 0, 800, 600, true)
		SaveFocusedWindow()
		other := testWindow(0, 1000, 100, 400, 300)
		testWatchRoot()
		testFocus(other)
		testUnmap(g) // minimized
		RestoreFocus()
		if !testSawActivate(g) {
			t.Error("no request to the window manager to activate the minimized game")
		}
		testWindowMap(g)
		testFocus(other)
		RestoreFocus()
		if testSawActivate(g) {
			t.Error("asked the window manager although the game is on screen")
		}
		if f := testFocused(); f != g {
			t.Errorf("focus 0x%x, want the game 0x%x", f, g)
		}
	})
}

// A new program becomes the saved window, a stray click does not.
func TestFollowNewProgram(t *testing.T) {
	x11Child(t, "TestFollowNewProgram", func(t *testing.T) {
		terminal := game(0, 0, 0, 800, 600, false)
		other := testWindow(0, 1000, 100, 400, 300)
		setRootWindowsForTest("_NET_CLIENT_LIST", terminal, other)
		SaveFocusedWindow()
		if FollowNewProgram() {
			t.Error("followed with nothing new")
		}
		launched := game(0, 800, 0, 800, 600, true)
		setRootWindowsForTest("_NET_CLIENT_LIST", terminal, other, launched)
		if !FollowNewProgram() {
			t.Fatal("the launched game was not followed")
		}
		testFocus(other) // the stray click
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", other)
		if FollowNewProgram() {
			t.Error("followed a window that was already open")
		}
		RestoreFocus()
		if f := testFocused(); f != launched {
			t.Errorf("focus 0x%x after hide, want the launched game 0x%x", f, launched)
		}
	})
}

// Hide within one poll of a new program leaves focus and pointer alone.
func TestReturnFocusLeavesNewProgram(t *testing.T) {
	x11Child(t, "TestReturnFocusLeavesNewProgram", func(t *testing.T) {
		g := game(0, 0, 0, 800, 600, true)
		setRootWindowsForTest("_NET_CLIENT_LIST", g)
		SaveFocusedWindow()
		launched := game(0, 800, 0, 800, 600, false)
		setRootWindowsForTest("_NET_CLIENT_LIST", g, launched)
		testMovePointer(1000, 300)
		ReturnFocus()
		if f := testFocused(); f != launched {
			t.Errorf("focus on 0x%x, want the new program 0x%x", f, launched)
		}
		pointerAt(t, 1000, 300, "pointer on the new program")
	})
}

// The usual hide: focus and pointer go back to the fullscreen game.
func TestReturnFocusToSavedGame(t *testing.T) {
	x11Child(t, "TestReturnFocusToSavedGame", func(t *testing.T) {
		g := game(0, 800, 0, 800, 600, true)
		other := testWindow(0, 0, 0, 800, 600)
		setRootWindowsForTest("_NET_CLIENT_LIST", g, other)
		SaveFocusedWindow()
		testFocus(other)
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", other)
		testMovePointer(100, 300)
		ReturnFocus()
		if f := testFocused(); f != g {
			t.Errorf("focus on 0x%x, want the game 0x%x", f, g)
		}
		pointerAt(t, 1200, 300, "pointer back in the game")
	})
}

// Windowed game: focus goes back, the pointer stays.
func TestReturnFocusWindowedNoWarp(t *testing.T) {
	x11Child(t, "TestReturnFocusWindowedNoWarp", func(t *testing.T) {
		g := game(0, 800, 0, 600, 400, false)
		other := testWindow(0, 0, 0, 800, 600)
		setRootWindowsForTest("_NET_CLIENT_LIST", g, other)
		SaveFocusedWindow()
		testFocus(other)
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", other)
		testMovePointer(100, 300)
		ReturnFocus()
		if f := testFocused(); f != g {
			t.Errorf("focus on 0x%x, want the game 0x%x", f, g)
		}
		pointerAt(t, 100, 300, "pointer left alone for a windowed game")
	})
}
