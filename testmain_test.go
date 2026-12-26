package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Points HOME and every XDG dir at a temp dir, so no test touches the real
// config or socket. The AUR check() runs the suite in the packager's session.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gamepad-osk-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME",
		"XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		p := filepath.Join(dir, v)
		if err := os.MkdirAll(p, 0700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		_ = os.Setenv(v, p)
	}
	for _, v := range []string{"SUDO_USER", "SUDO_UID", "SUDO_GID"} {
		_ = os.Unsetenv(v)
	}
	sockPath = initSockPath()                                          // computed at package init, from the real XDG_RUNTIME_DIR
	x11KeyFor = func(_ string, _ rune, usual int) int { return usual } // not the layout of this desktop
	waylandKeymap = func() string { return "" }
	kwinLayout = func() int { return -1 }
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// Config and socket paths are inside the temp dir
func TestIsolatedPaths(t *testing.T) {
	tmp := os.TempDir()
	for name, p := range map[string]string{"user config": UserConfigPath(), "socket": sockPath} {
		if rel, err := filepath.Rel(tmp, p); err != nil || strings.HasPrefix(rel, "..") {
			t.Errorf("%s path %s is not under %s", name, p, tmp)
		}
	}
}
