package main

import (
	"bufio"
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestRestoreFocusInvalidWindow verifies that RestoreFocus does not crash when
// the saved window ID is invalid (e.g., a Wine/Bottles fullscreen game window
// that is not viewable). Previously this caused a BadMatch X error that killed
// the process.
func TestRestoreFocusInvalidWindow(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no X11 display available")
	}
	// Force the X11 path -hasX11 is normally set by initX11Detection() after
	// SDL init, which never runs in tests.
	prev := hasX11
	hasX11 = true
	defer func() { hasX11 = prev }()

	// 0xDEADBEEF is a window ID that cannot exist -XSetInputFocus will return
	// BadMatch, which restore_focus() must handle without crashing.
	setPrevFocusedForTest(0xDEADBEEF)
	RestoreFocus() // must not panic or call os.Exit
}

func TestIsFullscreenActiveNoX11(t *testing.T) {
	prev := hasX11
	hasX11 = false
	defer func() { hasX11 = prev }()

	if IsFullscreenActive() {
		t.Error("IsFullscreenActive should return false when hasX11 is false")
	}
}

func TestIsFullscreenActiveWithDisplay(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no X11 display available")
	}
	prev := hasX11
	hasX11 = true
	defer func() { hasX11 = prev }()

	// Result depends on desktop state -just verify no crash
	result := IsFullscreenActive()
	t.Logf("IsFullscreenActive() = %v (depends on current desktop state)", result)
}

// Starts a private Xvfb and returns its DISPLAY.
// -noreset: else Xvfb wipes atoms when its last client disconnects.
func startXvfb(t *testing.T, size string) string {
	t.Helper()
	bin, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb not installed")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-displayfd", "3", "-screen", "0", size, "-nolisten", "tcp", "-noreset") //nolint:gosec,noctx // Xvfb from PATH, killed in Cleanup
	cmd.ExtraFiles = []*os.File{w}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatalf("Xvfb gave no display number: %v", err)
	}
	return ":" + strings.TrimSpace(line)
}

// The reads run in a child process, so an Xlib crash fails only this test.
func TestX11BadWindowReads(t *testing.T) {
	const gone = 0x3fffff0
	if os.Getenv("OSK_X11_BADWINDOW_CHILD") == "1" {
		hasX11 = true
		// A bare Xvfb lacks these atoms, setting a property creates them
		for _, atom := range []string{"_NET_WM_STATE", "_NET_WM_STATE_FULLSCREEN", "_NET_WM_STRUT_PARTIAL"} {
			setRootWindowsForTest(atom, 0)
		}
		setRootWindowsForTest("_NET_ACTIVE_WINDOW", gone)
		setRootWindowsForTest("_NET_CLIENT_LIST", gone)
		if IsFullscreenActive() {
			t.Error("a window that does not exist reads as fullscreen")
		}
		if top, bottom, left, right := GetStrutInsets(MonitorRect{W: 800, H: 600}); top|bottom|left|right != 0 {
			t.Errorf("insets %d %d %d %d from a window that does not exist", top, bottom, left, right)
		}
		fmt.Println("survived")
		return
	}
	display := startXvfb(t, "800x600x24")
	cmd := exec.Command(os.Args[0], "-test.run=^TestX11BadWindowReads$") //nolint:gosec,noctx // the test binary itself
	cmd.Env = append(os.Environ(), "OSK_X11_BADWINDOW_CHILD=1", "DISPLAY="+display)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "survived") {
		t.Fatalf("the reads ended the process (%v):\n%s", err, out)
	}
}

// Only XInput's BadDevice goes through, every other error is passed on.
func TestGoneDeviceErrorCodes(t *testing.T) {
	for _, c := range []struct {
		code, first int
		ignored     bool
	}{
		{129, 129, true},  // BadDevice
		{130, 129, false}, // BadEvent, XInput's next error
		{128, 129, false},
		{3, 129, false},  // BadWindow
		{8, 129, false},  // BadMatch
		{150, 150, true}, // another server's numbering
		{129, -1, false}, // no XInput
		{0, -1, false},
	} {
		if got := goneDeviceIgnoredForTest(c.code, c.first); got != c.ignored {
			t.Errorf("error %d with XInput's first error %d: ignored %v, want %v", c.code, c.first, got, c.ignored)
		}
	}
}

// An XIQueryDevice for a missing device gets BadDevice, the handler survives it.
func TestGoneDeviceSurvives(t *testing.T) {
	x11Child(t, "TestGoneDeviceSurvives", func(t *testing.T) {
		if got := installGoneDeviceHandler(); got != 1 {
			t.Fatalf("handler not installed (%d): Xvfb has XInput", got)
		}
		before := goneDeviceHitsForTest()
		if got := testQueryMissingDevice(); got != 0 {
			t.Fatalf("raw XIQueryDevice: %d", got)
		}
		// BadDevice, let through by the handler
		if hits := goneDeviceHitsForTest() - before; hits != 1 {
			t.Fatalf("%d BadDevice errors let through, want 1", hits)
		}
	})
}

// The app must start on systems without libXext, so it may only be loaded, not linked
func TestLibXextNotLinked(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	libs, err := f.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(libs, "libX11.so.6") {
		t.Fatalf("libX11 is not in %v: this test reads the wrong list", libs)
	}
	if slices.Contains(libs, "libXext.so.6") {
		t.Errorf("libXext is linked: %v", libs)
	}
}

// A missing library or call must read as "no SHAPE", never as a crash
func TestLoadXShape(t *testing.T) {
	if loadXShape("libno-such-library.so.1") {
		t.Error("a missing library loaded")
	}
	if loadXShape("libm.so.6") {
		t.Error("a library without the calls counted as loaded")
	}
	var found []string
	for _, dir := range []string{"/usr/lib", "/usr/lib64", "/usr/lib/*-linux-gnu*"} {
		m, _ := filepath.Glob(dir + "/libXext.so.6")
		found = append(found, m...)
	}
	if found == nil {
		t.Skip("no libXext here")
	}
	if !loadXShape(xextLib) {
		t.Error("libXext did not load")
	}
}
