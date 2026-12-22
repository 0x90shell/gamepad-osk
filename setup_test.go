package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestHasSystemd(_ *testing.T) {
	// Should not panic, just returns a bool
	_ = hasSystemd()
}

func TestIsGroupActiveInSession(_ *testing.T) {
	// Should not panic; result depends on current user's groups
	_ = isGroupActiveInSession("input")
	_ = isGroupActiveInSession("nonexistent-group-12345")
}

func TestGroupGID(t *testing.T) {
	// root group should always exist with GID 0
	gid := groupGID("root")
	if gid != 0 {
		t.Errorf("groupGID(\"root\") = %d, want 0", gid)
	}
	// Nonexistent group returns -1
	gid = groupGID("nonexistent-group-12345")
	if gid != -1 {
		t.Errorf("groupGID(\"nonexistent\") = %d, want -1", gid)
	}
}

func TestUdevRuleContent_Valid(t *testing.T) {
	if !strings.HasPrefix(udevRuleContent, "#") {
		t.Error("udev rule content should start with a comment")
	}
	if !strings.Contains(udevRuleContent, "KERNEL==\"event*\"") {
		t.Error("udev rule should contain event* rule")
	}
	if !strings.Contains(udevRuleContent, "KERNEL==\"uinput\"") {
		t.Error("udev rule should contain uinput rule")
	}
	if !strings.Contains(udevRuleContent, "GROUP=\"input\"") {
		t.Error("udev rule should set GROUP to input")
	}
}

func TestSystemdServiceContent_Valid(t *testing.T) {
	if !strings.Contains(systemdServiceTemplate, "[Unit]") {
		t.Error("service template should contain [Unit]")
	}
	if !strings.Contains(systemdServiceTemplate, "[Service]") {
		t.Error("service template should contain [Service]")
	}
	if !strings.Contains(systemdServiceTemplate, "[Install]") {
		t.Error("service template should contain [Install]")
	}
	if !strings.Contains(systemdServiceTemplate, "%s") { //nolint:govet // not a format string
		t.Errorf("service template should contain %s placeholder for binary path", "%%s")
	}
}

func TestSetupDiagnose_NoPanic(_ *testing.T) {
	// Smoke test: runDiagnose must not panic.
	// Redirect stdout to suppress diagnostic output during tests.
	old := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	defer func() { os.Stdout = old }()
	_ = runDiagnose("")
}

func TestIsUserInGroup(t *testing.T) {
	// root group always exists
	_, err := isUserInGroup("root")
	if err != nil {
		t.Errorf("isUserInGroup(\"root\") error: %v", err)
	}
	// Nonexistent group should return false, no error
	inGroup, err := isUserInGroup("nonexistent-group-12345")
	if err != nil {
		t.Errorf("isUserInGroup(\"nonexistent\") error: %v", err)
	}
	if inGroup {
		t.Error("should not be in nonexistent group")
	}
}

func TestRealUser(t *testing.T) {
	t.Setenv("USER", "root")
	t.Setenv("SUDO_USER", "alice")
	old := geteuid
	t.Cleanup(func() { geteuid = old })

	geteuid = func() int { return 0 }
	if got := realUser(); got != "alice" {
		t.Errorf("under sudo: %q, want alice", got)
	}
	geteuid = func() int { return 1000 }
	if got := realUser(); got != "root" {
		t.Errorf("not root: %q, want $USER", got)
	}
	geteuid = func() int { return 0 }
	t.Setenv("SUDO_USER", "")
	if got := realUser(); got != "root" {
		t.Errorf("root without sudo: %q, want root", got)
	}
}

func ruleLines(s string) []string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// The rule and unit --setup --install writes match the files packages ship.
func TestSetupFilesMatchRepo(t *testing.T) {
	udev, err := os.ReadFile("gamepad-osk.udev")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ruleLines(udevRuleContent), ruleLines(string(udev)); !slices.Equal(got, want) {
		t.Errorf("built-in udev rule differs from gamepad-osk.udev:\n%q\n%q", got, want)
	}
	unit, err := os.ReadFile("gamepad-osk.service")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprintf(systemdServiceTemplate, "/usr/bin/gamepad-osk"), string(unit); got != want {
		t.Errorf("built-in unit differs from gamepad-osk.service:\n%s\n---\n%s", got, want)
	}
}

func installOutput(t *testing.T) (int, string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = f
	code := runInstall("")
	os.Stdout = old
	out, _ := os.ReadFile(f.Name())
	_ = f.Close()
	return code, string(out)
}

// An unwritable file makes --install exit 1 and say so.
func TestRunInstallExitCode(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("as root runInstall writes /etc")
	}
	t.Setenv("XDG_CURRENT_DESKTOP", "") // no reload of a GNOME developer's session
	t.Run("ok", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		code, out := installOutput(t)
		if code != 0 || !strings.Contains(out, "Setup complete.") {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
	})
	t.Run("config not writable", func(t *testing.T) {
		dir := t.TempDir()
		blocker := dir + "/file"
		if err := os.WriteFile(blocker, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", blocker) // a file, so MkdirAll fails
		code, out := installOutput(t)
		if code != 1 || !strings.Contains(out, "Setup finished with errors") || strings.Contains(out, "Setup complete.") {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
	})
}

type fakeGNOME struct {
	desktop  string // empty: GNOME
	noIBus   bool
	noInit   bool // no systemd
	root     bool
	env      string // of the running ibus-daemon
	reload   error
	reloaded int
}

func (g *fakeGNOME) start(t *testing.T) (home, path string) {
	t.Helper()
	oldIBus, oldEnv, oldUID, oldInit, oldReload := hasIBus, ibusEnviron, geteuid, hasSystemd, reloadUserEnv
	t.Cleanup(func() {
		hasIBus, ibusEnviron, geteuid, hasSystemd, reloadUserEnv = oldIBus, oldEnv, oldUID, oldInit, oldReload
	})
	hasIBus = func() bool { return !g.noIBus }
	hasSystemd = func() bool { return !g.noInit }
	ibusEnviron = func() string { return g.env }
	reloadUserEnv = func() error { g.reloaded++; return g.reload }
	geteuid = func() int {
		if g.root {
			return 0
		}
		return 1000
	}
	if g.desktop == "" {
		g.desktop = "GNOME"
	}
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CURRENT_DESKTOP", g.desktop)
	return home, home + "/.config/environment.d/90-gamepad-osk.conf"
}

func stdoutOf(t *testing.T, f func()) string {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = out
	f()
	os.Stdout = old
	_ = out.Close()
	b, _ := os.ReadFile(out.Name())
	return string(b)
}

// On GNOME a user's install turns on IBus hex input and reloads systemd's environment. Elsewhere it writes nothing.
func TestInstallAccents(t *testing.T) {
	for _, c := range []struct {
		name   string
		g      fakeGNOME
		writes bool
		says   string
	}{
		{"gnome", fakeGNOME{}, true, "log out and in"},
		{"ubuntu", fakeGNOME{desktop: "ubuntu:GNOME"}, true, "log out and in"},
		{"classic", fakeGNOME{desktop: "GNOME-Classic:GNOME"}, true, "log out and in"},
		{"reload fails", fakeGNOME{reload: errors.New("no bus")}, true, "Restart the computer to turn accents on"},
		{"on already", fakeGNOME{env: "IBUS_ENABLE_CTRL_SHIFT_U=1\n"}, true, "[✓] on"},
		{"kde", fakeGNOME{desktop: "KDE"}, false, ""},
		{"a name with GNOME in it", fakeGNOME{desktop: "X-GNOME-Like"}, false, ""},
		{"flashback", fakeGNOME{desktop: "GNOME-Flashback:GNOME"}, false, ""},
		{"budgie", fakeGNOME{desktop: "Budgie:GNOME"}, false, ""},
		{"phosh", fakeGNOME{desktop: "GNOME:Phosh"}, false, ""},
		{"no ibus", fakeGNOME{noIBus: true}, false, ""},
		{"no systemd", fakeGNOME{noInit: true}, false, "Fix: set IBUS_ENABLE_CTRL_SHIFT_U=1"},
		{"root", fakeGNOME{root: true}, false, "skipped as root"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, path := c.g.start(t)
			ok := false
			out := stdoutOf(t, func() { ok = installAccents() })
			got, err := os.ReadFile(path) //nolint:gosec // G304: a temp dir path
			if !ok || (err == nil) != c.writes || !strings.Contains(out, c.says) || (c.says == "" && out != "") {
				t.Errorf("ok %v, file error %v, want written %v and %q in:\n%s", ok, err, c.writes, c.says, out)
			}
			if !c.writes {
				if c.g.reloaded != 0 {
					t.Error("reloaded systemd with nothing written")
				}
				return
			}
			if !slices.Equal(ruleLines(string(got)), []string{"IBUS_ENABLE_CTRL_SHIFT_U=1"}) {
				t.Errorf("file is %q", got)
			}
			if c.g.env != "" {
				if strings.Contains(out, "log out") {
					t.Errorf("asks for a new login with accents on:\n%s", out)
				}
				return
			}
			if c.g.reloaded != 1 || !strings.Contains(out, path) {
				t.Errorf("%d reloads, want 1; output without the file's path?\n%s", c.g.reloaded, out)
			}
			if c.g.reload == nil && !strings.Contains(out, "Undo: delete the file") {
				t.Errorf("no undo:\n%s", out)
			}
		})
	}
}

func TestInstallAccentsKeepsAnEditedFile(t *testing.T) {
	g := fakeGNOME{reload: errors.New("no bus")}
	_, path := g.start(t)
	if out := stdoutOf(t, func() { installAccents() }); strings.Contains(out, "log out and in") || !strings.Contains(out, "Undo:") {
		t.Errorf("a failed reload:\n%s", out)
	}
	g.reload = nil
	if out := stdoutOf(t, func() { installAccents() }); !strings.Contains(out, "log out and in") || g.reloaded != 2 {
		t.Errorf("a second run after a failed reload: %d reloads, want 2:\n%s", g.reloaded, out)
	}
	mine := "# IBUS_ENABLE_CTRL_SHIFT_U=1\n"
	if err := os.WriteFile(path, []byte(mine), 0600); err != nil {
		t.Fatal(err)
	}
	out := stdoutOf(t, func() { installAccents() })
	got, _ := os.ReadFile(path) //nolint:gosec // G304: a temp dir path
	if string(got) != mine || g.reloaded != 2 || !strings.Contains(out, "has no IBUS_ENABLE_CTRL_SHIFT_U=1 line") {
		t.Errorf("file is %q, output:\n%s", got, out)
	}
	mine = "IBUS_ENABLE_CTRL_SHIFT_U=1\nMINE=1\n"
	if err := os.WriteFile(path, []byte(mine), 0600); err != nil {
		t.Fatal(err)
	}
	_ = stdoutOf(t, func() { installAccents() })
	if got, _ := os.ReadFile(path); string(got) != mine || g.reloaded != 3 { //nolint:gosec // G304: a temp dir path
		t.Errorf("a file with the setting and more: now %q, %d reloads, want 3", got, g.reloaded)
	}
	if os.Geteuid() == 0 {
		return // root reads any file
	}
	if err := os.Chmod(path, 0200); err != nil {
		t.Fatal(err)
	}
	ok := true
	out = stdoutOf(t, func() { ok = installAccents() })
	_ = os.Chmod(path, 0600)
	if got, _ := os.ReadFile(path); ok || string(got) != mine || !strings.Contains(out, "permission denied") { //nolint:gosec // G304: a temp dir path
		t.Errorf("a file it cannot read: ok %v, now %q, output:\n%s", ok, got, out)
	}
}

func TestInstallAccentsFailureExits1(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("as root runInstall writes /etc")
	}
	var g fakeGNOME
	home, _ := g.start(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(home+"/.config", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home+"/.config/environment.d", nil, 0600); err != nil { // a file, so MkdirAll fails
		t.Fatal(err)
	}
	if code, out := installOutput(t); code != 1 || !strings.Contains(out, "Setup finished with errors") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func TestDiagnoseAccents(t *testing.T) {
	const set = "IBUS_ENABLE_CTRL_SHIFT_U=1\n"
	for _, c := range []struct {
		name string
		g    fakeGNOME
		file string
		want string
	}{
		{"on", fakeGNOME{env: "A=1\n" + set}, "", "[✓]"},
		{"on by IBus's other name", fakeGNOME{env: "IBUS_ENABLE_CONTROL_SHIFT_U=1\n"}, "", "[✓]"},
		{"next login", fakeGNOME{env: "A=1\n"}, set, "on after you log out and in"},
		{"commented out", fakeGNOME{}, "#" + set, "has no IBUS_ENABLE_CTRL_SHIFT_U=1 line"},
		{"off", fakeGNOME{env: "NOT_" + set}, "", "Fix: gamepad-osk --setup --install"},
		{"no systemd", fakeGNOME{noInit: true}, set, "Fix: set IBUS_ENABLE_CTRL_SHIFT_U=1"},
		{"kde", fakeGNOME{desktop: "KDE"}, "", ""},
		{"root", fakeGNOME{root: true}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, path := c.g.start(t)
			if c.file != "" {
				if err := os.MkdirAll(home+"/.config/environment.d", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(c.file), 0600); err != nil {
					t.Fatal(err)
				}
			}
			out := stdoutOf(t, diagnoseAccents)
			if !strings.Contains(out, c.want) || (c.want == "" && out != "") {
				t.Errorf("want %q in:\n%s", c.want, out)
			}
			if got, _ := os.ReadFile(path); string(got) != c.file { //nolint:gosec // G304: a temp dir path
				t.Errorf("the check changed the file: %q", got)
			}
		})
	}
}

func TestSystemdExecPath(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/gamepad-osk":         "/usr/bin/gamepad-osk",
		"/home/a b/gamepad-osk":        `"/home/a b/gamepad-osk"`,
		"/opt/100%/gamepad-osk":        "/opt/100%%/gamepad-osk",
		"/opt/$x/gamepad-osk":          "/opt/$$x/gamepad-osk",
		`/opt/a"b/gamepad-osk`:         `"/opt/a\"b/gamepad-osk"`,
		`/opt/a\b c/gamepad-osk`:       `"/opt/a\\b c/gamepad-osk"`,
		"/home/o'neil/bin/gamepad-osk": `"/home/o'neil/bin/gamepad-osk"`,
	} {
		if got := systemdExecPath(in); got != want {
			t.Errorf("systemdExecPath(%q) = %q, want %q", in, got, want)
		}
	}
}
