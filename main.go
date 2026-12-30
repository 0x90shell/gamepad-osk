package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"syscall"
)

// releaseVersion is the last release. A git build adds the commit (withRevision).
// -ldflags "-X main.version=..." replaces it.
const releaseVersion = "3.0.0"

var version = releaseVersion

func init() {
	if version != releaseVersion {
		return // set at link time
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		var rev string
		var modified bool
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				modified = s.Value == "true"
			}
		}
		version = withRevision(version, rev, modified)
	}
}

// withRevision adds the git commit as semver build metadata, so a dev build isn't taken
// for the release. The result is 3.0.0+git.0d08c62, or .modified with uncommitted changes.
func withRevision(v, rev string, modified bool) string {
	if rev == "" {
		return v
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	v += "+git." + rev
	if modified {
		v += ".modified"
	}
	return v
}

var Verbose bool

type options struct {
	toggle, version, help bool
	setup, install        bool
	daemon, verbose       bool
	settings              bool
	device, theme, config string
	unknown               []string // ignored with a warning
}

// parseArgs only parses. main acts once every argument is read.
func parseArgs(args []string) (options, error) {
	var o options
	value := func(i *int, flag, what string) (string, error) {
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s requires %s", flag, what)
		}
		*i++
		return args[*i], nil
	}
	i := 0
	for i < len(args) {
		var err error
		switch args[i] {
		case "--toggle":
			o.toggle = true
		case "--version", "-V":
			o.version = true
		case "--help", "-h":
			o.help = true
		case "--setup":
			o.setup = true
		case "--install":
			o.install = true
		case "--daemon":
			o.daemon = true
		case "--settings":
			o.settings = true
		case "--verbose", "-v":
			o.verbose = true
		case "--device", "-d":
			o.device, err = value(&i, "--device", "a path")
		case "--theme", "-t":
			o.theme, err = value(&i, "--theme", "a name")
			o.theme = strings.ToLower(o.theme) // any case, as in the config
		case "--config", "-c":
			o.config, err = value(&i, "--config", "a path")
		default:
			if strings.HasPrefix(args[i], "/") {
				o.device = args[i]
			} else {
				o.unknown = append(o.unknown, args[i])
			}
		}
		if err != nil {
			return o, err
		}
		i++
	}
	return o, nil
}

var longOptions = []string{"--toggle", "--version", "--help", "--setup", "--install",
	"--daemon", "--verbose", "--device", "--theme", "--config", "--settings"}

// unknownArgWarning says an argument is ignored. It names the closest long option for a typo.
func unknownArgWarning(arg string) string {
	msg := fmt.Sprintf("Warning: unknown option %q, ignored", arg)
	if !strings.HasPrefix(arg, "-") {
		return msg
	}
	best, bestDist := "", 3
	for _, opt := range longOptions {
		if d := editDistance(arg, opt); d < bestDist {
			best, bestDist = opt, d
		}
	}
	if best != "" {
		msg += fmt.Sprintf(" (did you mean %s?)", best)
	}
	return msg
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// SDL needs the first thread, so keep the main goroutine there.
func init() { runtime.LockOSThread() }

func main() {
	opts, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	Verbose = opts.verbose
	for _, arg := range opts.unknown {
		fmt.Fprintln(os.Stderr, unknownArgWarning(arg))
	}
	if opts.version {
		fmt.Printf("gamepad-osk v%s\n", version)
		os.Exit(0)
	}
	devicePath, themeName, configPath := opts.device, opts.theme, opts.config
	if configPath != "" {
		if configPath, err = checkConfigFlag(configPath); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	}
	if opts.help {
		printHelp(ReadConfig(configPath))
		os.Exit(0)
	}
	if opts.settings {
		if opts.toggle || opts.setup || opts.install || opts.daemon || opts.theme != "" {
			fmt.Fprintln(os.Stderr, "Warning: --settings opens the settings window; --toggle, --setup, --install, --daemon and --theme are ignored")
		}
		os.Exit(runSettings(configPath, devicePath))
	}
	if opts.toggle {
		if IPCSend("toggle") {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "No running instance, starting new...")
	}
	daemon, setupMode, installMode := opts.daemon, opts.setup, opts.install

	// --install requires --setup
	if installMode && !setupMode {
		fmt.Fprintln(os.Stderr, "Error: --install requires --setup")
		fmt.Fprintln(os.Stderr, "Usage: gamepad-osk --setup --install")
		os.Exit(1)
	}

	// --setup mode: diagnose or install, then exit
	if setupMode {
		os.Exit(runSetup(installMode, configPath))
	}

	config := LoadConfig(configPath)
	startHidden := takeStartHidden()
	startSpot := takeEnv(startSpotEnv)

	fileTheme := config.Theme.Name
	// Flags override config
	if devicePath != "" {
		config.Gamepad.Device = devicePath
	}
	if err := applyThemeFlag(&config, themeName, startHidden); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		fmt.Fprintf(os.Stderr, "Available: %s\n", availableThemes())
		os.Exit(1)
	}

	// Check for existing instance before starting
	Debugf("Checking for existing instance...")
	if IPCSend("ping") {
		fmt.Fprintln(os.Stderr, "Error: another instance is already running")
		fmt.Fprintln(os.Stderr, "Use --toggle to show/hide, or stop the other instance first")
		os.Exit(1)
	}
	// Socket exists but we can't connect: may be owned by another user (sudo)
	if socketOwnedByOther(sockPath) {
		fmt.Fprintln(os.Stderr, "Error: another instance may be running (socket owned by different user)")
		fmt.Fprintln(os.Stderr, "Stop it: sudo pkill -x gamepad-osk")
		fmt.Fprintf(os.Stderr, "If already stopped: sudo rm %s\n", sockPath)
		os.Exit(1)
	}
	Debugf("No existing instance found")

	// A restart reruns this binary with these args and environment. Run sets
	// SDL variables the next start must choose again.
	self, selfErr := selfPath(os.Args[0])
	startEnv := os.Environ()

	app := NewApp(config)
	app.restartErr, app.startSpot = selfErr, startSpot
	if selfErr == nil {
		setsid, _ := exec.LookPath("setsid")
		l := newSettingsLaunch(self, configPath, opts.device, setsid, opts.verbose, startEnv)
		app.settings = &l
	}
	if daemon {
		app.daemon = true
		app.visible = false
	}
	if startHidden {
		app.visible = false
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sigCh
		app.quit()
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if app.restart.Load() {
		if selfErr == nil {
			argv, env := restartArgs(os.Args, startEnv, app.kb.cursorSpot())
			if app.themePicked || ReadConfig(configPath).Theme.Name != fileTheme {
				argv = withoutThemeFlag(argv)
			}
			selfErr = syscall.Exec(self, argv, env) //nolint:gosec // G204: our own binary. Same PID: systemd and --daemon setups keep it
		}
		log.Printf("Restart failed: %v", selfErr)
		os.Exit(1)
	}
}

// startHiddenEnv makes the keyboard start hidden. A restart sets it so a settings save doesn't flash the keyboard up.
const startHiddenEnv = "GAMEPAD_OSK_START_HIDDEN"

// takeStartHidden reads startHiddenEnv and removes it, so child programs don't get it.
func takeStartHidden() bool {
	return takeEnv(startHiddenEnv) == "1"
}

// startSpotEnv holds the cursor's key over a restart: a settings save comes back to Theme, not to the first key.
const startSpotEnv = "GAMEPAD_OSK_START_KEY"

func takeEnv(name string) string {
	v := os.Getenv(name)
	_ = os.Unsetenv(name)
	return v
}

// selfPath is the binary a restart runs, found at start. After an upgrade it is the new file; os.Executable would name the deleted one.
func selfPath(arg0 string) (string, error) {
	path, err := exec.LookPath(arg0)
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

// applyThemeFlag puts the --theme name in the config. A restart keeps the config's theme if that one is gone:
// the settings window may have just deleted it.
func applyThemeFlag(cfg *Config, name string, restarted bool) error {
	if name == "" {
		return nil
	}
	if _, ok := Themes[name]; !ok {
		if restarted {
			log.Printf("Warning: theme %q is gone, using %s", name, cfg.Theme.Name)
			return nil
		}
		return fmt.Errorf("unknown theme %q", name)
	}
	cfg.Theme.Name = name
	return nil
}

// restartArgs returns the arguments as given and the environment with the keyboard hidden and the cursor's key.
func restartArgs(args, env []string, spot string) ([]string, []string) {
	env = slices.DeleteFunc(slices.Clone(env), func(e string) bool {
		return strings.HasPrefix(e, startHiddenEnv+"=") || strings.HasPrefix(e, startSpotEnv+"=")
	})
	return args, append(env, startHiddenEnv+"=1", startSpotEnv+"="+spot)
}

// withoutThemeFlag drops --theme and its name: a theme picked since the start, now in the config, wins over it.
func withoutThemeFlag(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--theme", "-t":
			i++
		case "--device", "-d", "--config", "-c": // the next one is their value, whatever it says
			out = append(out, args[i:min(i+2, len(args))]...)
			i++
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// buttonLabel returns the uppercase button name for a config value
func buttonLabel(name string) string {
	labels := map[string]string{
		"a": "A", "b": "B", "x": "X", "y": "Y",
		"lb": "LB", "rb": "RB", "lt": "LT (hold)", "rt": "RT",
		"l3": "L3 (stick click)", "r3": "R3 (stick click)",
		"start": "Start", "select": "Select", "guide": "Guide",
	}
	if l, ok := labels[name]; ok {
		return l
	}
	return strings.ToUpper(name)
}

func printHelp(cfg Config) {
	b := cfg.Gamepad.Buttons
	mouse := cfg.Gamepad.MouseStick
	if mouse == "" {
		mouse = "right"
	}
	nav := "left"
	if mouse == "left" {
		nav = "right"
	}
	mouseC := strings.ToUpper(mouse[:1]) + mouse[1:]
	navC := strings.ToUpper(nav[:1]) + nav[1:]

	var comboHelp string
	if cfg.Gamepad.ToggleCombo != "" {
		if _, err := parseComboString(cfg.Gamepad.ToggleCombo); err != nil {
			comboHelp = fmt.Sprintf("  INVALID: %s (%v)\n  Change in config: toggle_combo, combo_period_ms",
				cfg.Gamepad.ToggleCombo, err)
		} else {
			comboHelp = fmt.Sprintf("  Active: %-20s (%dms window)\n  Change in config: toggle_combo, combo_period_ms\n"+
				"  Buttons: a, b, x, y, lb, rb, lt, rt, l3, r3, start, select, guide, up, down, left, right",
				cfg.Gamepad.ToggleCombo, cfg.Gamepad.ComboPeriodMs)
		}
	} else {
		comboHelp = "  Disabled. Set in config:\n" +
			"    toggle_combo = guide+a         # 2-4 buttons, + separated\n" +
			"    combo_period_ms = 200          # timing window (ms)\n" +
			"  Buttons: a, b, x, y, lb, rb, lt, rt, l3, r3, start, select, guide, up, down, left, right"
	}

	fmt.Printf(`gamepad-osk v%s: on-screen keyboard for Linux, driven by a gamepad

USAGE
  gamepad-osk [options] [/dev/input/device]

OPTIONS
  --device, -d PATH    Input device (overrides config, overrides auto-detect)
  --theme, -t NAME     Color theme (overrides config)
  --config, -c PATH    Use only this config file and the themes folder beside it
  --toggle             Toggle the running instance (starts one if none runs)
  --daemon             Start hidden; show with the toggle combo or --toggle.
                       The close button hides instead of exiting
  --settings           Open the settings window
  --setup              Check device access, udev, input group, config, themes,
                       service, and accents on GNOME
  --setup --install    As a user: create your config and a user service, and
                       turn on accents on GNOME.
                       With sudo: the udev rule and a user service for all users
  --verbose, -v        Verbose logging (gamepad events, key injection, config)
  --version, -V        Print version and exit
  --help, -h           Show this help

DEVICE PRIORITY
  1. --device flag or bare /dev/input/... argument
  2. device = ... in config
  3. Auto-detect: /dev/input/gamepad0, then the first joystick or gamepad
     in /proc/bus/input/devices (mice and tablets are skipped)

CONTROLS (from config)
  %-24s Navigate keyboard
  %-24s Move mouse cursor
  %-24s Press highlighted key (hold to repeat)
  %-24s Close keyboard (tap); hold for mouse mode
  %-24s Backspace (hold to repeat)
  %-24s Space (hold to repeat)
  %-24s Shift
  %-24s Enter (hold to repeat)
  %-24s Left mouse click (hold to drag)
  %-24s Right mouse click
  %-24s Left mouse click (stick click)
  %-24s Caps Lock
  %-24s Toggle keyboard top/bottom
  %-24s Accent popup (on vowels, n, c, s: é, ñ, ß)
  Shift + up/down arrow     Adjust mouse sensitivity (saved to config)
                            (mouse off: sends Shift+Up/Down)

MOUSE MODE (hold close for mode_hold_ms; tap or hold it to go back, then tap to close)
  The keyboard shrinks to one line of buttons; clicks pass through it.
  Nav stick scrolls. A = left click, X = right click, Y = back,
  Shift + Y = forward, nav stick click = middle click, d-pad = arrow keys.

TOGGLE COMBO (config: toggle_combo)
%s

THEMES
  %s
  Cycle live with the Theme key (Shift = reverse); hold it for settings

CONFIG (first found)
  1. --config flag
  2. ~/.config/gamepad-osk/config (or $XDG_CONFIG_HOME/gamepad-osk/config)
  3. /etc/gamepad-osk/config
  4. config next to binary
  %s

NOTES
  The pad reconnects on its own when it drops (timeout, power-off, unplug).

REQUIREMENTS
  Runtime: sdl3, sdl3_ttf, wayland, libx11; promptfont is optional (see docs/install.md)
  Access to /dev/input and /dev/uinput: the udev rule, or the 'input' group
`,
		version,
		navC+" stick / D-pad",
		mouseLbl(cfg.Mouse.Enabled, mouseC+" stick"),
		buttonLabel(b.Press), buttonLabel(b.Close),
		buttonLabel(b.Backspace), buttonLabel(b.Space),
		buttonLabel(b.Shift), buttonLabel(b.Enter),
		mouseLbl(cfg.Mouse.Enabled, buttonLabel(b.LeftClick)),
		mouseLbl(cfg.Mouse.Enabled, buttonLabel(b.RightClick)),
		mouseLbl(cfg.Mouse.Enabled, mouseC+" stick click"),
		navC+" stick click",
		posToggleLabel(b.PositionToggle),
		"Shift + hold "+buttonLabel(b.Press),
		comboHelp,
		availableThemes(),
		configInUse())
}

// configInUse names the file the last config read used, for --help.
func configInUse() string {
	switch {
	case configSource.FromFlag:
		return "In use: " + configSource.Path + " (--config)"
	case configSource.Path != "":
		return "In use: " + configSource.Path
	}
	return "In use: none found, built-in defaults (" + UserConfigPath() + " is created on first run)"
}

func mouseLbl(enabled bool, label string) string {
	if !enabled {
		return "(disabled)"
	}
	return label
}

func posToggleLabel(name string) string {
	if name == "" {
		return "(disabled)"
	}
	return buttonLabel(name)
}

func availableThemes() string {
	var names []string
	for name := range Themes {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
