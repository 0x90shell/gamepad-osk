package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Debugf logs only when --verbose is set
func Debugf(format string, args ...any) {
	if Verbose {
		log.Printf("[DEBUG] "+format, args...) //nolint:gosec // G706: format string is from our code, not user input
	}
}

type Config struct {
	Theme   ThemeConfig
	Window  WindowConfig
	Keys    KeysConfig
	Gamepad GamepadConfig
	Mouse   MouseConfig
}

type ThemeConfig struct {
	Name      string
	KeyStyle  string // "square" or "rounded"
	KeyShadow bool
	KeyHints  string // "pad", "pad_color", "generic", "text" or "off": button hints on the keys
	Legend    bool   // what the other buttons do, in lines under the keys
}

type WindowConfig struct {
	Position     string // "bottom" or "top"
	Margin       int
	BottomMargin int // deprecated, migrated to Margin
	Opacity      float64
	PanelAvoid   bool // Wayland: respect panel exclusive zones (false = always screen edge)
}

type KeysConfig struct {
	UnitSize      int
	Padding       int
	Scale         int // percentage of screen width (30-100, default 50)
	RepeatDelayMs int // ms before key repeat starts (default 400)
	RepeatRateMs  int // ms between repeats (default 80)
	// FollowCapsLock: a physical keyboard's Caps Lock flips the case of
	// our letters too, so they are sent with Shift flipped (default true)
	FollowCapsLock bool
}

type ButtonsConfig struct {
	Press          string
	Close          string
	Backspace      string
	Space          string
	Shift          string
	Enter          string
	LeftClick      string
	RightClick     string
	PositionToggle string
}

type GamepadConfig struct {
	Device        string
	Grab          bool
	Deadzone      float64
	NavCurve      int // 0-100: a small nav stick tilt repeats slower, 0 = off
	LongPressMs   int
	SwapXY        string // "auto", "true", "false": x and y trade codes (Xbox driver fix)
	SwapAB        string // "auto", "true", "false": a and b trade codes (Switch 2 Pro driver fix)
	Controller    string // auto, xbox, xbox360, playstation, ps4, ps3, nintendo, 8bitdo, generic (button names)
	MouseStick    string // "left" or "right" (nav uses the other stick)
	ToggleCombo   string // e.g. "select+start", empty = disabled
	ComboPeriodMs int    // timing window for combo detection (default 200)
	Buttons       ButtonsConfig
}

type MouseConfig struct {
	Enabled     bool
	Sensitivity int
	Curve       int // 0-100: a small tilt moves the pointer slower, full tilt unchanged; 0 = off
}

func DefaultConfig() Config {
	return Config{
		Theme:  ThemeConfig{Name: "matrix", KeyStyle: "square", KeyShadow: true, KeyHints: "pad"},
		Window: WindowConfig{Position: "bottom", Margin: 0, Opacity: 0.95, PanelAvoid: true},
		Keys:   KeysConfig{UnitSize: 0, Padding: 4, Scale: 50, RepeatDelayMs: 400, RepeatRateMs: 80, FollowCapsLock: true},
		Gamepad: GamepadConfig{
			Grab:          true,
			Deadzone:      0.25,
			LongPressMs:   500,
			SwapXY:        "auto",
			SwapAB:        "auto",
			Controller:    ProfileAuto,
			MouseStick:    "right",
			ComboPeriodMs: 200,
			Buttons: ButtonsConfig{
				Press:          "a",
				Close:          "b",
				Backspace:      "x",
				Space:          "y",
				Shift:          "lt",
				Enter:          "rt",
				LeftClick:      "rb",
				RightClick:     "lb",
				PositionToggle: "start",
			},
		},
		Mouse: MouseConfig{Enabled: true, Sensitivity: 10},
	}
}

// --- INI config parser/writer ---

// iniNote is one problem found while reading a config file: a value that
// is not valid, an unknown key or section, a key set twice, a line that
// is not key = value. The value it names is ignored and the setting keeps
// its default (or the earlier line's value).
type iniNote struct {
	Line int    // 1-based line number
	Key  string // section.key, empty for lines that have no key
	Msg  string // no line numbers, so notes compare across edits
	Prev int    // for a key set twice: the earlier line
}

func (n iniNote) String() string {
	if n.Prev > 0 {
		return fmt.Sprintf("line %d: %s (also set on line %d, this line wins)", n.Line, n.Msg, n.Prev)
	}
	return fmt.Sprintf("line %d: %s", n.Line, n.Msg)
}

// parseINI reads an INI-style config file into a Config and logs every
// problem it finds, so ignored values are never silent.
// Supports [section] and [section.subsection] headers, key = value pairs,
// # comments, and inline # comments.
func parseINI(r io.Reader, cfg *Config) error {
	notes, err := parseINIKeys(r, cfg)
	for _, n := range notes {
		log.Printf("Warning: config %s", n) //nolint:gosec // G706: text from user's own config file
	}
	return err
}

// iniLine trims a raw line and a UTF-8 byte order mark, which some
// editors write at the start of a file.
func iniLine(raw string) string {
	return strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
}

// iniSection reports whether a trimmed line is a section header and
// returns its lower-case name. It allows an inline comment after the
// header and spaces inside the brackets: "[ Theme ]  # look".
func iniSection(line string) (string, bool) {
	if idx := strings.Index(line, "#"); idx > 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if len(line) < 2 || line[0] != '[' || line[len(line)-1] != ']' {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(line[1 : len(line)-1])), true
}

// removedKeys were valid in older versions. They are ignored, with a note
// that the line can be deleted.
var removedKeys = map[string]bool{"keys.font_size": true}

// parseINIKeys parses r into cfg and returns the problems it found,
// without logging them.
func parseINIKeys(r io.Reader, cfg *Config) ([]iniNote, error) {
	scanner := bufio.NewScanner(r)
	section := ""
	var notes []iniNote
	lineNo := 0
	seen := map[string]int{}        // section.key -> line it was last set
	badSection := map[string]bool{} // unknown sections already noted
	var key, val string

	note := func(k, format string, args ...any) {
		notes = append(notes, iniNote{Line: lineNo, Key: k, Msg: fmt.Sprintf(format, args...)})
	}
	bad := func(kind string, using any) {
		note(section+"."+key, "%s.%s = %q is not %s, using %v", section, key, val, kind, using)
	}
	setInt := func(dst *int) {
		if n, err := strconv.Atoi(val); err == nil {
			*dst = n
		} else {
			bad("a whole number", *dst)
		}
	}
	setFloat := func(dst *float64) {
		// ParseFloat takes "nan" and "inf", and NaN passes every range check
		if f, err := strconv.ParseFloat(val, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			*dst = f
		} else {
			bad("a number (use a dot: 0.8)", *dst)
		}
	}
	// setWord takes a value from a fixed list (names, auto, true, ...) in any case
	setWord := func(dst *string) { *dst = strings.ToLower(val) }
	setBool := func(dst *bool) {
		if b, err := strconv.ParseBool(val); err == nil {
			*dst = b
		} else {
			bad("true or false", *dst)
		}
	}
	skip := func() {
		k := section + "." + key
		if removedKeys[k] {
			note(k, "%s is no longer used and is ignored (the line can be deleted)", k)
		} else {
			note(k, "unknown key %s ignored (check for typos)", k)
		}
	}

	for scanner.Scan() {
		lineNo++
		line := iniLine(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if name, ok := iniSection(line); ok {
			section = name
			continue
		}

		// Strip inline comments (but not inside values - no values contain #)
		if idx := strings.Index(line, "#"); idx > 0 {
			line = strings.TrimSpace(line[:idx])
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			note("", "%q is not a key = value line, ignored", line)
			continue
		}
		key = strings.ToLower(strings.TrimSpace(parts[0]))
		val = strings.TrimSpace(parts[1])
		// Strip quotes from TOML-migrated values
		if len(val) >= 2 && (val[0] == '"' && val[len(val)-1] == '"' || val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}

		if !knownSections[section] {
			if !badSection[section] {
				badSection[section] = true
				note("", "unknown section [%s], keys under it are ignored (check section headers)", section)
			}
			continue
		}
		k := section + "." + key
		if prev, ok := seen[k]; ok {
			notes = append(notes, iniNote{Line: lineNo, Key: k, Msg: k + " is set twice", Prev: prev})
		}
		seen[k] = lineNo

		switch section {
		case "theme":
			switch key {
			case "name":
				setWord(&cfg.Theme.Name)
			case "key_style":
				setWord(&cfg.Theme.KeyStyle)
			case "key_shadow":
				setBool(&cfg.Theme.KeyShadow)
			case "key_hints":
				setWord(&cfg.Theme.KeyHints)
			case "legend":
				setBool(&cfg.Theme.Legend)
			default:
				skip()
			}
		case "window":
			switch key {
			case "position":
				setWord(&cfg.Window.Position)
			case "margin":
				setInt(&cfg.Window.Margin)
			case "bottom_margin":
				setInt(&cfg.Window.BottomMargin)
			case "opacity":
				setFloat(&cfg.Window.Opacity)
			case "panel_avoid":
				setBool(&cfg.Window.PanelAvoid)
			default:
				skip()
			}
		case "keys":
			switch key {
			case "unit_size":
				setInt(&cfg.Keys.UnitSize)
			case "padding":
				setInt(&cfg.Keys.Padding)
			case "scale":
				setInt(&cfg.Keys.Scale)
			case "repeat_delay_ms":
				setInt(&cfg.Keys.RepeatDelayMs)
			case "repeat_rate_ms":
				setInt(&cfg.Keys.RepeatRateMs)
			case "follow_caps_lock":
				setBool(&cfg.Keys.FollowCapsLock)
			default:
				skip()
			}
		case "gamepad":
			switch key {
			case "device":
				cfg.Gamepad.Device = val
			case "grab":
				setBool(&cfg.Gamepad.Grab)
			case "deadzone":
				setFloat(&cfg.Gamepad.Deadzone)
			case "nav_curve":
				setInt(&cfg.Gamepad.NavCurve)
			case "long_press_ms":
				setInt(&cfg.Gamepad.LongPressMs)
			case "swap_xy":
				setWord(&cfg.Gamepad.SwapXY)
			case "swap_ab":
				setWord(&cfg.Gamepad.SwapAB)
			case "controller":
				setWord(&cfg.Gamepad.Controller)
			case "mouse_stick":
				setWord(&cfg.Gamepad.MouseStick)
			case "toggle_combo":
				cfg.Gamepad.ToggleCombo = val
			case "combo_period_ms":
				setInt(&cfg.Gamepad.ComboPeriodMs)
			default:
				skip()
			}
		case "gamepad.buttons":
			switch key {
			case "press":
				setWord(&cfg.Gamepad.Buttons.Press)
			case "close":
				setWord(&cfg.Gamepad.Buttons.Close)
			case "backspace":
				setWord(&cfg.Gamepad.Buttons.Backspace)
			case "space":
				setWord(&cfg.Gamepad.Buttons.Space)
			case "shift":
				setWord(&cfg.Gamepad.Buttons.Shift)
			case "enter":
				setWord(&cfg.Gamepad.Buttons.Enter)
			case "left_click":
				setWord(&cfg.Gamepad.Buttons.LeftClick)
			case "right_click":
				setWord(&cfg.Gamepad.Buttons.RightClick)
			case "position_toggle":
				setWord(&cfg.Gamepad.Buttons.PositionToggle)
			default:
				skip()
			}
		case "mouse":
			switch key {
			case "enabled":
				setBool(&cfg.Mouse.Enabled)
			case "sensitivity":
				setInt(&cfg.Mouse.Sensitivity)
			case "curve":
				setInt(&cfg.Mouse.Curve)
			default:
				skip()
			}
		}
	}

	return notes, scanner.Err()
}

// writeINI writes a Config in INI format with inline comments.
// Used for initial config creation - comments help users understand each setting.
func writeINI(w io.Writer, cfg Config) error {
	var b strings.Builder
	kv := func(key, val string) string { return key + " = " + val }
	kvf := func(key string, val any) string { return fmt.Sprintf("%s = %v", key, val) }
	line := func(s, comment string) string { return fmt.Sprintf("%-29s# %s\n", s, comment) }

	b.WriteString("# gamepad-osk configuration\n\n")

	b.WriteString("[theme]\n")
	b.WriteString(line(kv("name", cfg.Theme.Name), "see --help for the list (saved when changed on the keyboard)"))
	b.WriteString(line(kv("key_style", cfg.Theme.KeyStyle), "square or rounded"))
	b.WriteString(line(kv("key_shadow", strconv.FormatBool(cfg.Theme.KeyShadow)), "drop shadow under keys"))
	b.WriteString(line(kv("key_hints", cfg.Theme.KeyHints), "button hint on Backspace, Space, Enter, Shift and Caps: pad (its own icons), pad_color, generic, text (its names) or off"))
	b.WriteString(line(kv("legend", strconv.FormatBool(cfg.Theme.Legend)), "lines under the keys saying what the other buttons do, drawn like key_hints"))
	b.WriteString("\n")

	b.WriteString("[window]\n")
	b.WriteString(line(kv("position", cfg.Window.Position), "bottom or top (saved when changed on the keyboard)"))
	b.WriteString(line(kvf("margin", cfg.Window.Margin), "pixels from screen edge (0-10000)"))
	b.WriteString(line(kv("opacity", strconv.FormatFloat(cfg.Window.Opacity, 'f', -1, 64)), "0.2-1.0 (1.0 = fully opaque)"))
	b.WriteString(line(kv("panel_avoid", strconv.FormatBool(cfg.Window.PanelAvoid)), "Wayland: respect panel spacing (false = always screen edge)"))
	b.WriteString("\n")

	b.WriteString("[keys]\n")
	b.WriteString(line(kvf("unit_size", cfg.Keys.UnitSize), "0 = auto-scale, or fixed pixel size (0-1000)"))
	b.WriteString(line(kvf("padding", cfg.Keys.Padding), "pixels between keys (0-100)"))
	b.WriteString(line(kvf("scale", cfg.Keys.Scale), "percentage of screen width (30-100)"))
	b.WriteString(line(kvf("repeat_delay_ms", cfg.Keys.RepeatDelayMs), "ms before key repeat starts (100-2000)"))
	b.WriteString(line(kvf("repeat_rate_ms", cfg.Keys.RepeatRateMs), "ms between repeats (20-500)"))
	b.WriteString(line(kvf("follow_caps_lock", cfg.Keys.FollowCapsLock), "follow a physical Caps Lock (false = send letters as shown)"))
	b.WriteString("\n")

	b.WriteString("[gamepad]\n")
	b.WriteString("# driver fixes, decided for each pad that connects: auto suits almost every pad\n")
	b.WriteString(line(kv("swap_xy", cfg.Gamepad.SwapXY), "auto = trade x and y on Xbox pads (xpad, xpadneo, xone or an Xbox name), true = always, false = never"))
	b.WriteString(line(kv("swap_ab", cfg.Gamepad.SwapAB), "auto = trade a and b on the Switch 2 Pro (hid-nintendo), true = always, false = never; not for confirm on the right"))
	b.WriteString("# your choices\n")
	b.WriteString(line(kv("device", cfg.Gamepad.Device), "empty = auto-detect, or /dev/input/eventX"))
	b.WriteString(line(kvf("grab", cfg.Gamepad.Grab), "grab device when visible (prevents input bleed to game)"))
	b.WriteString(line(kv("deadzone", strconv.FormatFloat(cfg.Gamepad.Deadzone, 'f', -1, 64)), "stick deadzone (0.0-1.0)"))
	b.WriteString(line(kvf("nav_curve", cfg.Gamepad.NavCurve), "0-100, a small nav stick tilt repeats slower (0 = off)"))
	b.WriteString(line(kvf("long_press_ms", cfg.Gamepad.LongPressMs), "ms to hold for the accent popup or a lone Super (100-5000)"))
	b.WriteString(line(kv("controller", cfg.Gamepad.Controller), "button names: auto (first-party pads by ID, else generic), xbox, xbox360, playstation, ps4, ps3, nintendo, 8bitdo, generic"))
	b.WriteString(line(kv("mouse_stick", cfg.Gamepad.MouseStick), "left or right - nav uses the other stick"))
	b.WriteString(line(kv("toggle_combo", cfg.Gamepad.ToggleCombo), "built-in show/hide combo (empty = disabled, use --toggle/evsieve)"))
	b.WriteString("                             # format: button+button (2-4 buttons, + separated)\n")
	b.WriteString("                             # buttons: a, b, x, y, lb, rb, lt, rt, l3, r3, start, select, guide,\n")
	b.WriteString("                             #          up, down, left, right (or dpad_up, dpad_down, etc.)\n")
	b.WriteString("                             # examples: guide+a, l3+r3, select+start, select+start+lb+rb\n")
	b.WriteString(line(kvf("combo_period_ms", cfg.Gamepad.ComboPeriodMs), "ms window for all combo buttons to be held (50-2000)"))
	b.WriteString("\n")

	b.WriteString("[gamepad.buttons]\n")
	b.WriteString("# button names: a, b, x, y, lb, rb, lt, rt, start, select\n")
	b.WriteString("# a, b, x, y are places: bottom, right, left, top. Confirm on the right: press = b, close = a\n")
	b.WriteString("# one action per button: if two actions share a button, all buttons use the defaults\n")
	b.WriteString(line(kv("press", cfg.Gamepad.Buttons.Press), "press highlighted key"))
	b.WriteString(line(kv("close", cfg.Gamepad.Buttons.Close), "close keyboard (daemon mode: hides instead)"))
	b.WriteString(line(kv("backspace", cfg.Gamepad.Buttons.Backspace), "backspace"))
	b.WriteString(line(kv("space", cfg.Gamepad.Buttons.Space), "space"))
	b.WriteString(line(kv("shift", cfg.Gamepad.Buttons.Shift), "shift (hold)"))
	b.WriteString("# stick clicks: the mouse stick's click is left click, the other is Caps Lock (they follow mouse_stick); l3 and r3 are not used here\n")
	b.WriteString("# with [mouse] enabled = false, the click buttons and the mouse stick's click are free for other actions\n")
	b.WriteString(line(kv("enter", cfg.Gamepad.Buttons.Enter), "enter"))
	b.WriteString(line(kv("left_click", cfg.Gamepad.Buttons.LeftClick), "left mouse button (hold to drag)"))
	b.WriteString(line(kv("right_click", cfg.Gamepad.Buttons.RightClick), "right mouse button"))
	b.WriteString(line(kv("position_toggle", cfg.Gamepad.Buttons.PositionToggle), "toggle keyboard top/bottom (empty = disabled)"))
	b.WriteString("\n")

	b.WriteString("[mouse]\n")
	b.WriteString(line(kvf("enabled", cfg.Mouse.Enabled), "the mouse: cursor on mouse_stick, and the clicks"))
	b.WriteString(line(kvf("sensitivity", cfg.Mouse.Sensitivity), "1-50, higher = faster cursor (Shift+up/down adjusts live and saves)"))
	b.WriteString(line(kvf("curve", cfg.Mouse.Curve), "0-100, a small tilt moves the cursor slower, full tilt unchanged (0 = off)"))

	_, err := io.WriteString(w, b.String())
	return err
}

// migrateFromTOML converts a TOML config file to INI format.
// TOML key=value is a superset of INI - just strip quotes from string values.
// Returns the new config path, or error.
func migrateFromTOML(tomlPath, newPath string) error {
	in, err := os.Open(tomlPath) //nolint:gosec // G304: config path from known locations
	if err != nil {
		return fmt.Errorf("opening TOML config: %w", err)
	}
	defer func() { _ = in.Close() }()

	// Read TOML, strip quotes, write INI
	var b strings.Builder
	b.WriteString("# gamepad-osk configuration (migrated from config.toml)\n")
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		// Pass through comments and blanks; normalize section header indentation
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			b.WriteString(line + "\n")
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			b.WriteString(trimmed + "\n")
			continue
		}

		// key = value - strip quotes from value
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			// Strip TOML string quotes
			if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
				val = val[1 : len(val)-1]
			}
			b.WriteString(key + " = " + val + "\n")
		} else {
			b.WriteString(line + "\n")
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading TOML config: %w", err)
	}

	if err := mkdirOwned(filepath.Dir(newPath)); err != nil {
		return fmt.Errorf("creating config dir: %w", err)
	}
	if err := os.WriteFile(newPath, []byte(b.String()), 0644); err != nil { //nolint:gosec // G306: user config
		return fmt.Errorf("writing INI config: %w", err)
	}
	ownBySudoUser(newPath)

	bakPath := tomlPath + ".v1.bak"
	if err := os.Rename(tomlPath, bakPath); err != nil {
		log.Printf("Warning: could not rename %s to %s: %v", tomlPath, bakPath, err)
	}

	log.Printf("Migrated %s → %s (old file renamed to %s)", tomlPath, newPath, bakPath)
	return nil
}

var sudoHomeResolved string // cached sudo-aware home dir (log once)

// configDir returns the gamepad-osk config directory (XDG standard).
// When run via sudo, resolves the real user's home via SUDO_USER.
func configDir() string {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		if sudoHomeResolved == "" {
			sudoHomeResolved = os.Getenv("HOME")
			if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" && sudoHomeResolved == "/root" {
				if u, err := user.Lookup(sudoUser); err == nil {
					sudoHomeResolved = u.HomeDir
					Debugf("sudo detected, using %s's home: %s", sudoUser, sudoHomeResolved)
				}
			}
		}
		xdg = filepath.Join(sudoHomeResolved, ".config")
	}
	return filepath.Join(xdg, "gamepad-osk")
}

// UserConfigPath returns the user's config file path.
func UserConfigPath() string {
	return filepath.Join(configDir(), "config")
}

// legacyConfigPath returns the old TOML config path for migration.
func legacyConfigPath() string {
	return filepath.Join(configDir(), "config.toml")
}

// configSearchPaths returns the read-only config locations searched after
// the user config: system config, then next to the binary. The working
// directory is not searched: a stray file named config there would be read
// and copied into the user config. Portable use: -c config.
// A variable so tests can replace it.
var configSearchPaths = func() []string {
	paths := []string{"/etc/gamepad-osk/config"}
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), "config"))
	}
	return paths
}

// configSource records which file LoadConfig read.
var configSource struct {
	Path     string // empty: no file found, defaults used
	FromFlag bool   // Path came from --config
}

// LoadConfig reads the config (see loadConfig) and, without --config,
// creates the user config on first run.
func LoadConfig(overridePath string) Config {
	return loadConfig(overridePath, true)
}

// ReadConfig reads the config like LoadConfig but never writes a file:
// no first-run creation, no TOML migration. For --help and --setup.
func ReadConfig(overridePath string) Config {
	return loadConfig(overridePath, false)
}

func loadConfig(overridePath string, create bool) Config {
	cfg := DefaultConfig()

	userPath := UserConfigPath()
	legacyPath := legacyConfigPath()

	// Auto-migrate: TOML → INI if legacy exists and new does not
	if create && overridePath == "" {
		if _, err := os.Stat(userPath); os.IsNotExist(err) {
			if _, err := os.Stat(legacyPath); err == nil {
				if migErr := migrateFromTOML(legacyPath, userPath); migErr != nil {
					log.Printf("Warning: config migration failed: %v", migErr)
				}
			}
		}
	}

	// Priority: user config > system config > next to binary > cwd.
	// --config replaces the search: it is the only file read.
	paths := []string{overridePath}
	if overridePath == "" {
		paths = append([]string{userPath}, configSearchPaths()...)
	}

	// Saves go to the --config file even if reading it fails below.
	configSource.Path, configSource.FromFlag = overridePath, overridePath != ""
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil { //nolint:gosec // G703: config paths are trusted
			f, err := os.Open(p) //nolint:gosec // G304: config paths are trusted
			if err != nil {
				log.Printf("Warning: cannot open %s: %v", p, err) //nolint:gosec // G706: log format from our code
				continue
			}
			if parseErr := parseINI(f, &cfg); parseErr != nil {
				log.Printf("Warning: error parsing %s: %v", p, parseErr) //nolint:gosec // G706: log format from our code
			} else {
				Debugf("Loaded config from %s", p)
			}
			_ = f.Close()
			configSource.Path = p
			break
		}
	}

	// Backward compat: migrate bottom_margin → margin
	if cfg.Window.BottomMargin != 0 {
		if cfg.Window.Margin == 0 {
			cfg.Window.Margin = cfg.Window.BottomMargin
		} else {
			log.Printf("Warning: both 'margin' and deprecated 'bottom_margin' are set; using 'margin = %d'. Remove 'bottom_margin' from your config.", cfg.Window.Margin)
		}
	}

	// Auto-create user config if it doesn't exist (not with --config).
	// Prefer copying from a system/binary config file; fall back to writing defaults.
	if _, err := os.Stat(userPath); create && overridePath == "" && os.IsNotExist(err) {
		copied := false
		for _, src := range paths[1:] { // skip user path itself
			if _, err := os.Stat(src); err == nil { //nolint:gosec // G703: config paths are trusted
				if copyFile(src, userPath) == nil {
					log.Printf("Created user config at %s (copied from %s)", userPath, src) //nolint:gosec // G706: paths from our own config search, not user input
					copied = true
				}
				break
			}
		}
		if !copied {
			if err := mkdirOwned(filepath.Dir(userPath)); err == nil {
				if f, err := os.Create(userPath); err == nil { //nolint:gosec // G304: user config path
					if writeErr := writeINI(f, cfg); writeErr == nil {
						log.Printf("Created user config at %s", userPath)
					}
					_ = f.Close()
					ownBySudoUser(userPath)
				}
			}
		}
	}

	return cfg
}

// saveValue sets one key in the config file that saves go to (the
// --config file, else the user config). Only that line changes; comments,
// blank lines and unknown keys stay as the user wrote them. A missing file
// is created with the defaults first.
func saveValue(section, key, value string) {
	path := UserConfigPath()
	if configSource.FromFlag {
		path = configSource.Path
	} else if err := mkdirOwned(filepath.Dir(path)); err != nil {
		saveFailed(path, err)
		return
	}

	data, err := os.ReadFile(path) //nolint:gosec // G304: user config path
	created := os.IsNotExist(err)
	if created {
		var b strings.Builder
		if err := writeINI(&b, DefaultConfig()); err != nil {
			saveFailed(path, err)
			return
		}
		data, err = []byte(b.String()), nil
	}
	if err != nil {
		saveFailed(path, err)
		return
	}
	edited := setINIValue(data, section, key, value)
	if err := checkINIEdit(data, edited, section, key, value); err != nil {
		saveFailed(path, err)
		return
	}
	if err := writeConfigFile(path, edited); err != nil {
		saveFailed(path, err)
		return
	}
	if created {
		ownBySudoUser(path)
	}
}

// writeConfigFile replaces a config file so that a crash or a full disk
// leaves the old file or the new one, never a cut one: it writes a temp
// file next to the real file and renames it over. It follows symlinks, so a
// dotfile manager's link stays a link, and the new file keeps the old one's
// mode and owner. A read-only file is not replaced. In a folder the app
// cannot write to, it writes in place as before.
func writeConfigFile(path string, data []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if os.IsNotExist(err) {
		target = path
	} else if err != nil {
		return err
	}
	mode := os.FileMode(0644)
	old, statErr := os.Stat(target)
	if statErr == nil {
		mode = old.Mode().Perm()
		if err := syscall.Access(target, 2); err != nil { // W_OK
			return &os.PathError{Op: "open", Path: target, Err: err}
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return os.WriteFile(target, data, mode) //nolint:gosec // G306: config file, not secrets
	}
	name := tmp.Name()
	defer func() {
		if name != "" {
			_ = os.Remove(name) // failed before the rename
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	if statErr == nil && geteuid() == 0 {
		if st, ok := old.Sys().(*syscall.Stat_t); ok {
			if err := lchown(name, int(st.Uid), int(st.Gid)); err != nil {
				return err
			}
		}
	}
	if err := os.Rename(name, target); err != nil {
		return err
	}
	name = ""
	return nil
}

// checkINIEdit guards every save: the edited file must load to exactly
// the old settings plus the one new value, with the same notes about
// every other key (unknown keys, bad values).
// Anything else means the edit misread the file, and nothing is written.
func checkINIEdit(old, edited []byte, section, key, value string) error {
	want := DefaultConfig()
	wantNotes, err := parseINIKeys(strings.NewReader(string(old)), &want)
	if err != nil {
		return err
	}
	if _, err := parseINIKeys(strings.NewReader("["+section+"]\n"+key+" = "+value+"\n"), &want); err != nil {
		return err
	}
	got := DefaultConfig()
	gotNotes, err := parseINIKeys(strings.NewReader(string(edited)), &got)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(got, want) || !slices.Equal(otherNotes(gotNotes, section+"."+key), otherNotes(wantNotes, section+"."+key)) {
		return fmt.Errorf("could not change %s.%s without touching other settings, file left as is", section, key)
	}
	return nil
}

// otherNotes returns the messages of notes about anything but key. Line
// numbers are left out: an added line moves the lines below it.
func otherNotes(notes []iniNote, key string) []string {
	var out []string
	for _, n := range notes {
		if n.Key != key {
			out = append(out, n.Msg)
		}
	}
	return out
}

// setINIValue returns data with section.key set to value. It replaces
// the last matching line (the one parseINI uses), keeping its indent,
// quotes and inline comment. A missing key goes after the section's last
// key, a missing section at the end. Line endings follow the file.
func setINIValue(data []byte, section, key, value string) []byte {
	text := string(data)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}

	match, lastKey, header := -1, -1, -1
	current := ""
	for i, raw := range lines {
		line := iniLine(strings.TrimSuffix(raw, "\r"))
		if name, ok := iniSection(line); ok {
			current = name
			if name == section {
				header, lastKey = i, i
			}
			continue
		}
		if current != section || line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if eq := strings.Index(line, "="); eq > 0 {
			lastKey = i
			if strings.ToLower(strings.TrimSpace(line[:eq])) == key {
				match = i
			}
		}
	}

	switch {
	case match >= 0:
		cr := strings.HasSuffix(lines[match], "\r")
		lines[match] = replaceINIValue(strings.TrimSuffix(lines[match], "\r"), value)
		if cr {
			lines[match] += "\r"
		}
	case header >= 0:
		lines = slices.Insert(lines, lastKey+1, key+" = "+value+strings.TrimSuffix(eol, "\n"))
	default:
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, strings.TrimSuffix(eol, "\n"))
		}
		cr := strings.TrimSuffix(eol, "\n")
		lines = append(lines, "["+section+"]"+cr, key+" = "+value+cr)
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// replaceINIValue swaps the value in one key = value line. The inline
// comment stays at its column when the new value fits, and quotes stay
// if the old value had them.
func replaceINIValue(line, value string) string {
	eq := strings.Index(line, "=")
	end, comment := len(line), ""
	if idx := strings.Index(line, "#"); idx > eq {
		end, comment = idx, line[idx:]
	}
	if old := strings.TrimSpace(line[eq+1 : end]); len(old) >= 2 && old[0] == '"' && old[len(old)-1] == '"' {
		value = `"` + value + `"`
	}
	out := line[:eq+1] + " " + value
	if comment == "" {
		return out
	}
	if len(out) < end {
		return out + strings.Repeat(" ", end-len(out)) + comment
	}
	return out + " " + comment
}

// saveWarned is set after the first failed save, so a read-only config
// warns once, not on every theme change.
var saveWarned bool

func saveFailed(path string, err error) {
	if !saveWarned {
		log.Printf("Warning: cannot save to %s: %v (changes last until exit)", path, err) //nolint:gosec // G706: path from our config search
		saveWarned = true
	}
}

// checkConfigFlag returns the absolute path of a --config file, or an
// error if it is missing, a directory or unreadable.
func checkConfigFlag(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("config file %s: %w", path, pathErr(err))
	}
	if info.IsDir() {
		return "", fmt.Errorf("config file %s is a directory", path)
	}
	f, err := os.Open(abs) //nolint:gosec // G304: path given by the user with --config
	if err != nil {
		return "", fmt.Errorf("config file %s: %w", path, pathErr(err))
	}
	_ = f.Close()
	return abs, nil
}

// pathErr drops the operation and path from an *os.PathError, which the
// caller already names.
func pathErr(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	return err
}

// SaveTheme writes the current theme name to the user config file.
func SaveTheme(themeName string) {
	saveValue("theme", "name", themeName)
}

// SaveSensitivity writes the current mouse sensitivity to the user config file.
func SaveSensitivity(value int) {
	saveValue("mouse", "sensitivity", strconv.Itoa(value))
}

// SavePosition writes the current position (top/bottom) to the user config file.
func SavePosition(top bool) {
	pos := "bottom"
	if top {
		pos = "top"
	}
	saveValue("window", "position", pos)
}

func copyFile(src, dst string) error {
	if err := mkdirOwned(filepath.Dir(dst)); err != nil {
		return err
	}
	in, err := os.Open(src) //nolint:gosec // G304: user file path
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst) //nolint:gosec // G304: user file path
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	ownBySudoUser(dst)
	_, err = io.Copy(out, in)
	return err
}

// Under sudo the user config lives in the real user's home (configDir).
// Folders and files the app creates there are given to that user, so a
// sudo run never leaves root-owned files the user cannot save to.
// Variables so tests can fake root and record the calls.
var (
	geteuid  = os.Geteuid
	lchown   = os.Lchown
	homeOfID = func(uid int) (string, error) {
		u, err := user.LookupId(strconv.Itoa(uid))
		if err != nil {
			return "", err
		}
		return u.HomeDir, nil
	}
)

// sudoOwner returns the user who ran sudo, when the app runs as root
// through sudo.
func sudoOwner() (uid, gid int, home string, ok bool) {
	if geteuid() != 0 {
		return 0, 0, "", false
	}
	uid, err1 := strconv.Atoi(os.Getenv("SUDO_UID"))
	gid, err2 := strconv.Atoi(os.Getenv("SUDO_GID"))
	if err1 != nil || err2 != nil || uid == 0 {
		return 0, 0, "", false
	}
	home, err := homeOfID(uid)
	if err != nil {
		return 0, 0, "", false
	}
	return uid, gid, home, true
}

// ownBySudoUser gives a path the app just created to the sudo user, if it
// is inside that user's home. Elsewhere (root's own home) it stays root's.
func ownBySudoUser(path string) {
	uid, gid, home, ok := sudoOwner()
	if !ok || !strings.HasPrefix(path, home+string(filepath.Separator)) {
		return
	}
	if err := lchown(path, uid, gid); err != nil {
		log.Printf("Warning: cannot give %s to the sudo user: %v", path, err) //nolint:gosec // G706: path from our config search
	}
}

// mkdirOwned is os.MkdirAll that gives each folder it creates to the sudo
// user (see ownBySudoUser). Folders that already existed are not touched.
func mkdirOwned(dir string) error {
	var missing []string
	for d := dir; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			break
		}
		missing = append(missing, d)
	}
	if err := os.MkdirAll(dir, 0755); err != nil { //nolint:gosec // G301: config dir, not secrets
		return err
	}
	for _, d := range missing {
		ownBySudoUser(d)
	}
	return nil
}

// ValidateConfig checks config ranges and logs warnings.
// checkConfig returns a list of human-readable config issues without mutating cfg.
// Used by --setup to report problems before the user tries to start.
// knownSections lists all valid INI section headers.
var knownSections = map[string]bool{
	"theme": true, "window": true, "keys": true,
	"gamepad": true, "gamepad.buttons": true, "mouse": true,
}

// checkConfigFile scans the raw config file for unknown section headers.
// These cause silent key-dropping that checkConfig can't detect from the parsed struct.
func checkConfigFile(path string) []string {
	f, err := os.Open(path) //nolint:gosec // G304: user config path from known locations
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	scratch := DefaultConfig() // so notes name the real fallback values
	notes, _ := parseINIKeys(f, &scratch)
	issues := make([]string, 0, len(notes))
	for _, n := range notes {
		issues = append(issues, n.String())
	}
	return issues
}

// configRule is one check on a loaded config. checkConfig (--setup) lists
// every failing rule; ValidateConfig (start) logs it and, if the rule has
// a fix, applies it. Both use this one list, so they always agree.
type configRule struct {
	bad func(c Config) bool
	msg func(c Config) string
	fix func(c *Config, def Config) string // sets the fallback, returns it as text; nil: warn only
}

// minOpacity keeps the keyboard visible: at opacity 0 it would be invisible
// but still take the controller.
const minOpacity = 0.2

func outside[T int | float64](v, lo, hi T) bool { return v < lo || v > hi }

// rangeRule checks an int setting against [lo, hi]; the fix is the default.
func rangeRule(name string, lo, hi int, get func(*Config) *int) configRule {
	return configRule{
		bad: func(c Config) bool { return outside(*get(&c), lo, hi) },
		msg: func(c Config) string { return fmt.Sprintf("%s %d out of range [%d,%d]", name, *get(&c), lo, hi) },
		fix: func(c *Config, def Config) string { *get(c) = *get(&def); return strconv.Itoa(*get(c)) },
	}
}

// swapRule checks a driver fix: auto, true or false (empty means auto).
func swapRule(name string, get func(*Config) *string) configRule {
	return configRule{
		bad: func(c Config) bool {
			s := *get(&c)
			return s != "" && s != "auto" && s != "true" && s != "false"
		},
		msg: func(c Config) string {
			return fmt.Sprintf("%s %q is not valid (use auto, true, or false)", name, *get(&c))
		},
		fix: func(c *Config, def Config) string { *get(c) = *get(&def); return *get(c) },
	}
}

// buttonRule checks a [gamepad.buttons] name. Empty is allowed only where
// it means "disabled".
func buttonRule(name string, emptyOK bool, get func(*Config) *string) configRule {
	return configRule{
		bad: func(c Config) bool {
			v := *get(&c)
			if v == "" {
				return !emptyOK
			}
			_, ok := buttonTable(false)[v]
			return !ok
		},
		msg: func(c Config) string {
			return fmt.Sprintf("%s = %q is not a button (use a, b, x, y, lb, rb, lt, rt, start, select)", name, *get(&c))
		},
		fix: func(c *Config, def Config) string { *get(c) = *get(&def); return *get(c) },
	}
}

var configRules = []configRule{
	{
		bad: func(c Config) bool { _, ok := Themes[c.Theme.Name]; return !ok },
		msg: func(c Config) string { return fmt.Sprintf("unknown theme %q", c.Theme.Name) },
		fix: func(c *Config, def Config) string { c.Theme.Name = def.Theme.Name; return c.Theme.Name },
	},
	{
		bad: func(c Config) bool { return c.Theme.KeyStyle != "square" && c.Theme.KeyStyle != "rounded" },
		msg: func(c Config) string {
			return fmt.Sprintf("key_style %q is not valid (use square or rounded)", c.Theme.KeyStyle)
		},
		fix: func(c *Config, def Config) string { c.Theme.KeyStyle = def.Theme.KeyStyle; return c.Theme.KeyStyle },
	},
	{
		bad: func(c Config) bool {
			h := c.Theme.KeyHints
			return h != "pad" && h != "pad_color" && h != "generic" && h != "text" && h != "off"
		},
		msg: func(c Config) string {
			return fmt.Sprintf("key_hints %q is not valid (use pad, pad_color, generic, text or off)", c.Theme.KeyHints)
		},
		fix: func(c *Config, def Config) string { c.Theme.KeyHints = def.Theme.KeyHints; return c.Theme.KeyHints },
	},
	{
		bad: func(c Config) bool { return c.Window.Position != "bottom" && c.Window.Position != "top" },
		msg: func(c Config) string {
			return fmt.Sprintf("position %q is not valid (use bottom or top)", c.Window.Position)
		},
		fix: func(c *Config, def Config) string { c.Window.Position = def.Window.Position; return c.Window.Position },
	},
	rangeRule("margin", 0, 10000, func(c *Config) *int { return &c.Window.Margin }),
	{
		bad: func(c Config) bool { return outside(c.Window.Opacity, minOpacity, 1) },
		msg: func(c Config) string {
			return fmt.Sprintf("opacity %.2f out of range [%.1f,1]", c.Window.Opacity, minOpacity)
		},
		// Clamp rather than reset: 0.05 means "as clear as allowed".
		fix: func(c *Config, _ Config) string {
			c.Window.Opacity = min(max(c.Window.Opacity, minOpacity), 1)
			return strconv.FormatFloat(c.Window.Opacity, 'f', -1, 64)
		},
	},
	rangeRule("unit_size", 0, 1000, func(c *Config) *int { return &c.Keys.UnitSize }),
	rangeRule("padding", 0, 100, func(c *Config) *int { return &c.Keys.Padding }),
	rangeRule("scale", 30, 100, func(c *Config) *int { return &c.Keys.Scale }),
	rangeRule("repeat_delay_ms", 100, 2000, func(c *Config) *int { return &c.Keys.RepeatDelayMs }),
	rangeRule("repeat_rate_ms", 20, 500, func(c *Config) *int { return &c.Keys.RepeatRateMs }),
	{
		bad: func(c Config) bool { return outside(c.Gamepad.Deadzone, 0, 1) },
		msg: func(c Config) string { return fmt.Sprintf("deadzone %.2f out of range [0,1]", c.Gamepad.Deadzone) },
		fix: func(c *Config, def Config) string {
			c.Gamepad.Deadzone = def.Gamepad.Deadzone
			return strconv.FormatFloat(c.Gamepad.Deadzone, 'f', -1, 64)
		},
	},
	rangeRule("long_press_ms", 100, 5000, func(c *Config) *int { return &c.Gamepad.LongPressMs }),
	swapRule("swap_xy", func(c *Config) *string { return &c.Gamepad.SwapXY }),
	swapRule("swap_ab", func(c *Config) *string { return &c.Gamepad.SwapAB }),
	{
		bad: func(c Config) bool { return !validController(c.Gamepad.Controller) },
		msg: func(c Config) string {
			return fmt.Sprintf("controller %q is not valid (use auto, xbox, xbox360, playstation, ps4, ps3, nintendo, 8bitdo or generic)", c.Gamepad.Controller)
		},
		fix: func(c *Config, def Config) string {
			c.Gamepad.Controller = def.Gamepad.Controller
			return c.Gamepad.Controller
		},
	},
	{
		bad: func(c Config) bool { m := c.Gamepad.MouseStick; return m != "" && m != "left" && m != "right" },
		msg: func(c Config) string {
			return fmt.Sprintf("mouse_stick %q is not valid (use left or right)", c.Gamepad.MouseStick)
		},
		fix: func(c *Config, def Config) string {
			c.Gamepad.MouseStick = def.Gamepad.MouseStick
			return c.Gamepad.MouseStick
		},
	},
	{
		bad: func(c Config) bool {
			_, err := parseComboString(c.Gamepad.ToggleCombo)
			return err != nil
		},
		msg: func(c Config) string {
			_, err := parseComboString(c.Gamepad.ToggleCombo)
			return fmt.Sprintf("invalid toggle_combo %q: %v", c.Gamepad.ToggleCombo, err)
		},
		fix: func(c *Config, _ Config) string { c.Gamepad.ToggleCombo = ""; return "no combo (disabled)" },
	},
	rangeRule("combo_period_ms", 50, 2000, func(c *Config) *int { return &c.Gamepad.ComboPeriodMs }),
	buttonRule("press", false, func(c *Config) *string { return &c.Gamepad.Buttons.Press }),
	buttonRule("close", false, func(c *Config) *string { return &c.Gamepad.Buttons.Close }),
	buttonRule("backspace", false, func(c *Config) *string { return &c.Gamepad.Buttons.Backspace }),
	buttonRule("space", false, func(c *Config) *string { return &c.Gamepad.Buttons.Space }),
	buttonRule("shift", false, func(c *Config) *string { return &c.Gamepad.Buttons.Shift }),
	buttonRule("enter", false, func(c *Config) *string { return &c.Gamepad.Buttons.Enter }),
	buttonRule("left_click", false, func(c *Config) *string { return &c.Gamepad.Buttons.LeftClick }),
	buttonRule("right_click", false, func(c *Config) *string { return &c.Gamepad.Buttons.RightClick }),
	buttonRule("position_toggle", true, func(c *Config) *string { return &c.Gamepad.Buttons.PositionToggle }),
	{
		// Which action the user meant for the button is unknown, and
		// reverting one pair can clash with another: put back all buttons.
		bad: func(c Config) bool { return len(buttonClashes(c)) > 0 },
		msg: func(c Config) string { return strings.Join(buttonClashes(c), "; ") },
		fix: func(c *Config, def Config) string {
			c.Gamepad.Buttons = def.Gamepad.Buttons
			return "the default buttons for every action (" + buttonList(def.Gamepad.Buttons) + ")"
		},
	},
	rangeRule("sensitivity", 1, 50, func(c *Config) *int { return &c.Mouse.Sensitivity }),
	rangeRule("curve", 0, 100, func(c *Config) *int { return &c.Mouse.Curve }),
	rangeRule("nav_curve", 0, 100, func(c *Config) *int { return &c.Gamepad.NavCurve }),
}

// buttonList names each action's button, in config file order.
func buttonList(b ButtonsConfig) string {
	return fmt.Sprintf("press = %s, close = %s, backspace = %s, space = %s, shift = %s, "+
		"enter = %s, left_click = %s, right_click = %s, position_toggle = %s",
		b.Press, b.Close, b.Backspace, b.Space, b.Shift, b.Enter, b.LeftClick, b.RightClick, b.PositionToggle)
}

// buttonClashes lists buttons given to two actions. Stick clicks are taken
// by Caps Lock and left click (by mouse_stick), so an action on l3 or r3
// never fires. With the mouse off the clicks take no button.
func buttonClashes(c Config) []string {
	b := c.Gamepad.Buttons
	caps, mouse := "l3", "r3"
	if c.Gamepad.MouseStick == "left" {
		caps, mouse = "r3", "l3"
	}
	owner := map[string]string{caps: "Caps Lock (stick click)"}
	if c.Mouse.Enabled {
		owner[mouse] = "left click (stick click)"
	}
	var out []string
	for _, a := range []struct {
		name, button string
		click        bool
	}{
		{"press", b.Press, false}, {"close", b.Close, false}, {"backspace", b.Backspace, false},
		{"space", b.Space, false}, {"shift", b.Shift, false}, {"enter", b.Enter, false},
		{"left_click", b.LeftClick, true}, {"right_click", b.RightClick, true},
		{"position_toggle", b.PositionToggle, false},
	} {
		if a.button == "" || a.click && !c.Mouse.Enabled {
			continue
		}
		if prev, ok := owner[a.button]; ok {
			out = append(out, fmt.Sprintf("%s and %s are both on %s", prev, a.name, a.button))
			continue
		}
		owner[a.button] = a.name
	}
	return out
}

// checkConfig lists every rule the config breaks (for --setup).
func checkConfig(cfg Config) []string {
	var issues []string
	for _, r := range configRules {
		if r.bad(cfg) {
			issues = append(issues, r.msg(cfg))
		}
	}
	return issues
}

// ValidateConfig logs every rule the config breaks and applies the fixes,
// taking fallback values from DefaultConfig so the log and the value agree.
func ValidateConfig(cfg *Config) {
	def := DefaultConfig()
	for _, r := range configRules {
		if !r.bad(*cfg) {
			continue
		}
		msg := r.msg(*cfg)
		if r.fix == nil {
			log.Printf("Warning: %s", msg)
			continue
		}
		log.Printf("Warning: %s, using %s", msg, r.fix(cfg, def))
	}
}

// validController accepts auto, a profile ID, or empty (same as auto).
func validController(id string) bool {
	if id == "" || id == ProfileAuto {
		return true
	}
	_, ok := ControllerProfiles[id]
	return ok
}
