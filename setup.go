package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Packages (AUR) own the /usr/lib copies. As root, --setup --install writes /etc,
// which overrides them and never conflicts with pacman.
const (
	udevRulePkg    = "/usr/lib/udev/rules.d/80-gamepad-osk.rules"
	udevRuleEtc    = "/etc/udev/rules.d/80-gamepad-osk.rules"
	serviceUnitPkg = "/usr/lib/systemd/user/gamepad-osk.service"
	serviceUnitEtc = "/etc/systemd/user/gamepad-osk.service"
)

func firstExisting(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func writeSetupFile(label, path, content string) bool {
	existed := firstExisting(path) != ""
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil { //nolint:gosec // G301: system or user config dir
		fmt.Printf("  %-14s %s %v\n", label, colorRed("[✗]"), err)
		return false
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil { //nolint:gosec // G306: udev rules and units are world-readable
		fmt.Printf("  %-14s %s %v\n", label, colorRed("[✗]"), err)
		return false
	}
	note := ""
	if existed {
		note = " (updated)"
	}
	fmt.Printf("  %-14s %s %s%s\n", label, colorGreen("[✓]"), path, note)
	return true
}

// Kept in code, not go:embed, so a rule file cannot be swapped out. Keep in
// sync with gamepad-osk.udev.
const udevRuleContent = "# gamepad-osk: gamepad reading + virtual keyboard injection\n" +
	"KERNEL==\"event*\", SUBSYSTEM==\"input\", GROUP=\"input\", MODE=\"0660\", TAG+=\"uaccess\"\n" +
	"KERNEL==\"uinput\", SUBSYSTEM==\"misc\", OPTIONS+=\"static_node=uinput\", GROUP=\"input\", MODE=\"0660\", TAG+=\"uaccess\"\n"

const systemdServiceTemplate = `[Unit]
Description=gamepad-osk - Gamepad on-screen keyboard
After=graphical-session.target

[Service]
Type=simple
ExecStartPre=/bin/sleep 3
ExecStart=%s --daemon
Restart=on-failure
RestartSec=5

[Install]
WantedBy=graphical-session.target
`

// GNOME sends keys through IBus, which types accents from Ctrl+Shift+U codes only with this set
const (
	ibusHexVar     = "IBUS_ENABLE_CTRL_SHIFT_U"
	ibusHexContent = "# gamepad-osk: lets the accent popup type on GNOME\n" + ibusHexVar + "=1\n"
)

// Swapped in tests
var (
	hasSystemd = func() bool {
		_, err := os.Stat("/run/systemd/system")
		return err == nil
	}
	hasIBus = func() bool {
		_, err := exec.LookPath("ibus-daemon")
		return err == nil
	}
	ibusEnviron = readIBusEnviron
	// The next login may reuse this user's systemd, which reads environment.d only at start and on a reload
	reloadUserEnv = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
	}
)

// readIBusEnviron returns the environment of this user's running ibus-daemon, one variable per line.
func readIBusEnviron() string {
	names, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, name := range names {
		// Contains: NixOS runs it as .ibus-daemon-wrapped
		if comm, err := os.ReadFile(name); err != nil || !strings.Contains(string(comm), "ibus-daemon") { //nolint:gosec // G304: /proc path
			continue
		}
		if env, err := os.ReadFile(filepath.Join(filepath.Dir(name), "environ")); err == nil { //nolint:gosec // G304: /proc path
			return strings.ReplaceAll(string(env), "\x00", "\n")
		}
	}
	return ""
}

// setsIBusHex reports whether env (one variable per line) turns hex input on. IBus takes either name.
func setsIBusHex(env string) bool {
	for line := range strings.SplitSeq(env, "\n") {
		if strings.HasPrefix(line, ibusHexVar+"=") || strings.HasPrefix(line, "IBUS_ENABLE_CONTROL_SHIFT_U=") {
			return true
		}
	}
	return false
}

// needsIBusHex reports a GNOME Shell session (also "ubuntu:GNOME") with IBus. Flashback, Budgie and
// Phosh name GNOME too, but run another shell.
func needsIBusHex() bool {
	desktops := strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":")
	return slices.Contains(desktops, "GNOME") && !slices.Contains(desktops, "GNOME-Flashback") &&
		!slices.Contains(desktops, "Budgie") && !slices.Contains(desktops, "Phosh") && hasIBus()
}

// ibusHexPath ignores XDG_CONFIG_HOME: systemd reads its own, and a shell often sets another.
func ibusHexPath() string {
	return filepath.Join(os.Getenv("HOME"), ".config", "environment.d", "90-gamepad-osk.conf")
}

// diagnoseAccents is a note, not an issue: only accents need the setting.
func diagnoseAccents() {
	if !needsIBusHex() || geteuid() == 0 {
		return
	}
	path := ibusHexPath()
	content, err := os.ReadFile(path) //nolint:gosec // G304: user config path
	switch {
	case setsIBusHex(ibusEnviron()):
		fmt.Printf("  %-14s %s on\n", "accents", colorGreen("[✓]"))
	case !hasSystemd():
		fmt.Printf("  %-14s %s off: some apps get codes, such as 00e9\n", "accents", colorYellow("[!]"))
		fmt.Printf("  %-14s   %s\n", "", colorYellow("Fix: set "+ibusHexVar+"=1 for your whole session"))
	case err == nil && setsIBusHex(string(content)):
		fmt.Printf("  %-14s %s on after you log out and in (%s)\n", "accents", colorYellow("[!]"), path)
	case err == nil:
		fmt.Printf("  %-14s %s off: %s has no %s=1 line\n", "accents", colorYellow("[!]"), path, ibusHexVar)
		fmt.Printf("  %-14s   %s\n", "", colorYellow("Fix: add it, or delete the file and run gamepad-osk --setup --install"))
	default:
		fmt.Printf("  %-14s %s off: some apps get codes, such as 00e9\n", "accents", colorYellow("[!]"))
		fmt.Printf("  %-14s   %s\n", "", colorYellow("Fix: gamepad-osk --setup --install (without sudo)"))
	}
}

// installAccents writes the setting for this user. It never restarts IBus: that drops half-typed text in every app.
func installAccents() bool {
	if !needsIBusHex() {
		return true
	}
	if geteuid() == 0 {
		fmt.Printf("  %-14s %s skipped as root: run --setup --install as your user\n", "accents", colorDim("[~]"))
		return true
	}
	path := ibusHexPath()
	content, err := os.ReadFile(path) //nolint:gosec // G304: user config path
	if !hasSystemd() || (err == nil && !setsIBusHex(string(content))) {
		diagnoseAccents()
		return true
	}
	if err != nil && !os.IsNotExist(err) { // a file that is there stays as it is
		fmt.Printf("  %-14s %s %v\n", "accents", colorRed("[✗]"), err)
		return false
	}
	if err != nil && !writeSetupFile("accents", path, ibusHexContent) {
		return false
	}
	if setsIBusHex(ibusEnviron()) {
		diagnoseAccents()
		return true
	}
	lines := []string{
		"Accents work after you log out and in. To use them now, run this (it drops half-typed text):",
		"  systemctl --user restart org.freedesktop.IBus.session.GNOME.service",
		"Apps then lose Ctrl+Shift+U as a shortcut: it starts a character code.",
		"Undo: delete the file and restart the computer.",
	}
	if err := reloadUserEnv(); err != nil {
		fmt.Printf("  %-14s %s systemctl --user daemon-reload: %v. Restart the computer to turn accents on.\n", "", colorYellow("[!]"), err)
		lines = lines[2:]
	}
	for _, line := range lines {
		fmt.Printf("  %-14s   %s\n", "", colorDim(line))
	}
	return true
}

// canWritePath tests if we can create/write a file at the given path.
func canWritePath(path string) bool {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".gamepad-osk-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// runSetup performs system diagnostics (install=false) or deployment (install=true).
// configPath is the --config file, or empty.
func runSetup(install bool, configPath string) int {
	if install {
		return runInstall(configPath)
	}
	return runDiagnose(configPath)
}

func runDiagnose(configPath string) int {
	fmt.Printf("gamepad-osk v%s system check:\n", version)
	fmt.Println()

	if os.Geteuid() == 0 {
		fmt.Println(colorYellow("  Running as root: these results show root's access, not your user's."))
		fmt.Println(colorDim("  Run without sudo for an accurate check."))
		fmt.Println()
	}

	issues := 0
	configIssues := 0

	// Check device access first: udev rule status depends on this
	uinputOK := false
	switch f, err := os.OpenFile("/dev/uinput", os.O_RDWR, 0); { //nolint:gosec // G304: constant path
	case err == nil:
		_ = f.Close()
		uinputOK = true
		fmt.Printf("  %-14s %s writable\n", "/dev/uinput", colorGreen("[✓]"))
	case os.IsPermission(err):
		fmt.Printf("  %-14s %s permission denied\n", "/dev/uinput", colorRed("[✗]"))
		issues++
	case os.IsNotExist(err):
		fmt.Printf("  %-14s %s not found (sudo modprobe uinput)\n", "/dev/uinput", colorRed("[✗]"))
		issues++
	default:
		fmt.Printf("  %-14s %s %v\n", "/dev/uinput", colorRed("[✗]"), err)
		issues++
	}

	inputOK := false
	matches, _ := filepath.Glob("/dev/input/event*")
	if len(matches) == 0 {
		fmt.Printf("  %-14s %s no event devices found\n", "/dev/input", colorDim("[~]"))
	} else {
		for _, dev := range matches {
			if f, err := os.OpenFile(dev, os.O_RDONLY, 0); err == nil { //nolint:gosec // G304: /dev/input path
				_ = f.Close()
				inputOK = true
				break
			}
		}
		if inputOK {
			fmt.Printf("  %-14s %s readable\n", "/dev/input", colorGreen("[✓]"))
		} else {
			fmt.Printf("  %-14s %s permission denied on all event devices\n", "/dev/input", colorRed("[✗]"))
			issues++
		}
	}

	// udev rules: only flag as a problem if device access is also failing
	udevFound := false
	for _, path := range []string{udevRuleEtc, udevRulePkg} {
		if _, err := os.Stat(path); err == nil {
			fmt.Printf("  %-14s %s %s\n", "udev rules", colorGreen("[✓]"), path)
			udevFound = true
		}
	}
	if firstExisting(udevRuleEtc) != "" && firstExisting(udevRulePkg) != "" {
		fmt.Printf("  %-14s   %s\n", "", colorDim("the /etc copy overrides the package's; remove it unless you edited it"))
	}
	if !udevFound {
		if uinputOK && inputOK {
			fmt.Printf("  %-14s %s not installed (not needed: device access works)\n", "udev rules", colorDim("[~]"))
		} else {
			fmt.Printf("  %-14s %s not found\n", "udev rules", colorRed("[✗]"))
			issues++
		}
	}

	// 4. input group
	inGroup, _ := isUserInGroup("input")
	activeInSession := isGroupActiveInSession("input")
	switch {
	case inGroup && activeInSession:
		fmt.Printf("  %-14s %s member and active in session\n", "input group", colorGreen("[✓]"))
	case inGroup && !activeInSession:
		fmt.Printf("  %-14s %s member in /etc/group but NOT active in session (need re-login)\n",
			"input group", colorYellow("[!]"))
	case !inGroup:
		// Check if device access works anyway (logind ACLs)
		if f, err := os.OpenFile("/dev/uinput", os.O_RDWR, 0); err == nil { //nolint:gosec // G304: constant path
			_ = f.Close()
			fmt.Printf("  %-14s %s not a member, but device access works (logind ACL)\n",
				"input group", colorGreen("[✓]"))
		} else {
			fmt.Printf("  %-14s %s not a member\n", "input group", colorYellow("[!]"))
			fmt.Printf("  %-14s   %s\n", "", colorYellow("Fix: sudo usermod -aG input $USER"))
		}
	}

	// 5. config: the file the app would read (--config, else first found)
	// Quiet config parsing. The problems are listed below.
	log.SetOutput(io.Discard)
	cfg := ReadConfig(configPath)
	log.SetOutput(os.Stderr)
	if cfgPath := configSource.Path; cfgPath != "" {
		problems := checkConfigFile(cfgPath)
		problems = append(problems, checkConfig(cfg)...)
		if len(problems) > 0 {
			fmt.Printf("  %-14s %s %s\n", "config", colorYellow("[!]"), cfgPath)
			for _, issue := range problems {
				fmt.Printf("  %-14s   %s\n", "", colorYellow(issue))
			}
			fmt.Printf("  %-14s   %s\n", "", colorDim("Edit "+cfgPath+" to fix"))
			configIssues++
			issues++
		} else {
			fmt.Printf("  %-14s %s %s\n", "config", colorGreen("[✓]"), cfgPath)
		}
	} else {
		fmt.Printf("  %-14s %s %s (will be created on first run)\n", "config", colorDim("[~]"), UserConfigPath())
	}

	if len(themeFileNotes) > 0 {
		fmt.Printf("  %-14s %s %s\n", "themes", colorYellow("[!]"), themesDir(savePath()))
		for _, n := range themeFileNotes {
			fmt.Printf("  %-14s   %s\n", "", colorYellow(n))
		}
		configIssues++
		issues++
	}

	// 6. systemd service: check both system-wide and user-local paths
	if hasSystemd() {
		if unit := firstExisting(systemdUserServicePath(), serviceUnitEtc, serviceUnitPkg); unit != "" {
			fmt.Printf("  %-14s %s %s\n", "systemd", colorGreen("[✓]"), unit)
			if unit != serviceUnitPkg && firstExisting(serviceUnitPkg) != "" {
				fmt.Printf("  %-14s   %s\n", "", colorDim("this unit overrides the package's; remove it unless you edited it"))
			}
		} else {
			fmt.Printf("  %-14s %s user service not installed (optional)\n", "systemd", colorDim("[~]"))
		}
	} else {
		fmt.Printf("  %-14s %s not detected (skipped)\n", "systemd", colorDim("[~]"))
	}

	// 7. accents on GNOME
	diagnoseAccents()

	fmt.Println()
	if issues > 0 {
		if issues > configIssues {
			fmt.Println(colorYellow("  Permission issues found. Run: sudo gamepad-osk --setup --install"))
		}
		if configIssues > 0 {
			fmt.Println(colorYellow("  Config issues found. Fix the files named above, then re-run --setup to verify."))
		}
		return 1
	}
	fmt.Println(colorGreen("  All checks passed."))
	return 0
}

func runInstall(configPath string) int {
	fmt.Printf("gamepad-osk v%s setup:\n", version)
	fmt.Println()
	failed := false // a file could not be written: exit 1

	// 1. udev rules: the package's copy wins. Otherwise ours goes in /etc.
	switch {
	case firstExisting(udevRulePkg) != "":
		fmt.Printf("  %-14s %s %s (installed by your package)\n", "udev rules", colorGreen("[✓]"), udevRulePkg)
	case canWritePath(udevRuleEtc):
		if writeSetupFile("udev rules", udevRuleEtc, udevRuleContent) {
			// If udevd cannot load the rule now, it applies after a reboot or replug. So this only warns.
			ctx := context.Background()
			for _, step := range []struct{ label, arg string }{
				{"udev reload", "control --reload-rules"}, {"udev trigger", "trigger"},
			} {
				if out, err := exec.CommandContext(ctx, "udevadm", strings.Fields(step.arg)...).CombinedOutput(); err != nil { //nolint:gosec // G204: constant arguments
					fmt.Printf("  %-14s %s %s\n", step.label, colorYellow("[!]"), strings.TrimSpace(string(out)))
					fmt.Printf("  %-14s   %s\n", "", colorDim("The rule applies after a reboot or a replug."))
				} else {
					fmt.Printf("  %-14s %s\n", step.label, colorGreen("[✓]"))
				}
			}
		} else {
			failed = true
		}
	case firstExisting(udevRuleEtc) != "":
		fmt.Printf("  %-14s %s %s (installed; run with sudo to update)\n", "udev rules", colorGreen("[✓]"), udevRuleEtc)
	default:
		fmt.Printf("  %-14s %s skipped: needs root (system file)\n", "udev rules", colorDim("[~]"))
		fmt.Printf("  %-14s   %s\n", "", colorDim("Not needed if your package installed it. Otherwise run:"))
		fmt.Printf("  %-14s   %s\n", "", colorDim("sudo gamepad-osk --setup --install"))
	}

	// 2. config (not with --config, not as root: the user's first run creates it)
	userCfg := UserConfigPath()
	if geteuid() == 0 {
		fmt.Printf("  %-14s %s skipped as root: created by your user on first run\n", "config", colorDim("[~]"))
	} else if configPath != "" {
		fmt.Printf("  %-14s %s %s (--config, user config not created)\n", "config", colorDim("[~]"), configPath)
	} else if _, err := os.Stat(userCfg); err == nil {
		fmt.Printf("  %-14s %s %s (already exists)\n", "config", colorDim("[~]"), userCfg)
	} else {
		dir := filepath.Dir(userCfg)
		if err := os.MkdirAll(dir, 0755); err != nil { //nolint:gosec // G301: config dir
			fmt.Printf("  %-14s %s %v\n", "config", colorRed("[✗]"), err)
			failed = true
		} else {
			cfg := DefaultConfig()
			f, err := os.Create(userCfg) //nolint:gosec // G304: user config path
			if err != nil {
				fmt.Printf("  %-14s %s %v\n", "config", colorRed("[✗]"), err)
				failed = true
			} else {
				defer func() { _ = f.Close() }()
				if err := writeINI(f, cfg); err != nil {
					fmt.Printf("  %-14s %s %v\n", "config", colorRed("[✗]"), err)
					failed = true
				} else {
					fmt.Printf("  %-14s %s %s\n", "config", colorGreen("[✓]"), userCfg)
				}
			}
		}
	}

	// 3. systemd service: the package's unit wins. Root writes /etc. A user writes ~/.config
	// only when no system unit exists, since a user unit would shadow it.
	exePath := "/usr/bin/gamepad-osk"
	if exe, err := os.Executable(); err == nil {
		exePath = exe
	}
	unit := fmt.Sprintf(systemdServiceTemplate, systemdExecPath(exePath))
	switch system := firstExisting(serviceUnitPkg, serviceUnitEtc); {
	case !hasSystemd():
		fmt.Printf("  %-14s %s not detected\n", "systemd", colorDim("[~]"))
	case system == serviceUnitPkg:
		fmt.Printf("  %-14s %s %s (installed by your package)\n", "systemd", colorGreen("[✓]"), serviceUnitPkg)
	case geteuid() == 0:
		failed = !writeSetupFile("systemd", serviceUnitEtc, unit) || failed
	case system != "":
		fmt.Printf("  %-14s %s %s (installed system-wide)\n", "systemd", colorGreen("[✓]"), system)
	default:
		failed = !writeSetupFile("systemd", systemdUserServicePath(), unit) || failed
	}

	// 4. accents on GNOME
	failed = !installAccents() || failed

	// 5. group membership hint. Under sudo only the group counts, not device access.
	if inGroup, _ := isUserInGroup("input"); !inGroup {
		f, err := os.OpenFile("/dev/uinput", os.O_RDWR, 0) //nolint:gosec // G304: constant path
		if err == nil {
			_ = f.Close()
		}
		if err != nil || geteuid() == 0 { // works for this user via ACL otherwise
			name := realUser()
			if name == "" {
				name = "$USER"
			}
			fmt.Println()
			fmt.Printf("  %s\n", colorYellow("Note: add "+name+" to the input group:"))
			fmt.Printf("    sudo usermod -aG input %s\n", name)
		}
	}

	fmt.Println()
	if failed {
		fmt.Println(colorRed("  Setup finished with errors: see [✗] above."))
		return 1
	}
	fmt.Println(colorGreen("  Setup complete."))
	return 0
}

// systemdExecPath makes a path safe for ExecStart. systemd expands % and $ and splits on spaces.
func systemdExecPath(p string) string {
	p = strings.NewReplacer("%", "%%", "$", "$$").Replace(p)
	if !strings.ContainsAny(p, " \t\"'\\") {
		return p
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
}

func systemdUserServicePath() string {
	home := os.Getenv("HOME")
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		if u, err := os.UserHomeDir(); err == nil {
			home = u
		}
	}
	return filepath.Join(home, ".config", "systemd", "user", "gamepad-osk.service")
}
