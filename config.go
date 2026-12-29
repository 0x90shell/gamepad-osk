package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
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
	KeyHints  string // "pad", "pad_color", "generic", "text" or "off"
	Legend    bool   // button actions under the keys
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
	// Caps Lock on a physical keyboard flips letter case (default true)
	FollowCapsLock bool
	Layout         string // one of layoutNames: what the keys show
	Accents        string // "auto" or "codes": how the accent popup types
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
	NavCurve      int // 0-100: a small tilt repeats slower, 0 = off
	LongPressMs   int
	ModeHoldMs    int    // the Theme key's hold (settings window), the close hold (mouse mode), leaving the Pad Test
	SwapXY        string // "auto", "true", "false": Xbox driver fix
	SwapAB        string // "auto", "true", "false": Switch 2 Pro driver fix
	Controller    string // auto, xbox, xbox360, playstation, ps4, ps3, nintendo, 8bitdo, generic
	MouseStick    string // "left" or "right" (nav uses the other stick)
	ToggleCombo   string // e.g. "select+start", empty = disabled
	ComboPeriodMs int    // timing window for combo detection (default 200)
	Buttons       ButtonsConfig
}

type MouseConfig struct {
	Enabled     bool
	Sensitivity int
	Curve       int // 0-100: a small tilt moves slower, 0 = off
}

func DefaultConfig() Config {
	return Config{
		Theme:  ThemeConfig{Name: "matrix", KeyStyle: "square", KeyShadow: true, KeyHints: "pad"},
		Window: WindowConfig{Position: "bottom", Margin: 0, Opacity: 0.95, PanelAvoid: true},
		Keys:   KeysConfig{UnitSize: 0, Padding: 4, Scale: 50, RepeatDelayMs: 400, RepeatRateMs: 80, FollowCapsLock: true, Layout: "us", Accents: "auto"},
		Gamepad: GamepadConfig{
			Grab:          true,
			Deadzone:      0.25,
			LongPressMs:   500,
			ModeHoldMs:    2000,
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

// iniNote is one problem found in a config file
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

// parseINI reads an INI config and logs every problem
// Supports [section] and [section.subsection] headers, key = value pairs,
// # comments, and inline # comments.
func parseINI(r io.Reader, cfg *Config) error {
	notes, err := parseINIKeys(r, cfg)
	for _, n := range notes {
		log.Printf("Warning: config %s", n) //nolint:gosec // G706: text from user's own config file
	}
	return err
}

// iniLine trims a line and a UTF-8 BOM
func iniLine(raw string) string {
	return strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
}

// iniSection returns the lower-case name of a [section] header
func iniSection(line string) (string, bool) {
	if idx := strings.Index(line, "#"); idx > 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if len(line) < 2 || line[0] != '[' || line[len(line)-1] != ']' {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(line[1 : len(line)-1])), true
}

// Keys from older versions, ignored with a note
var removedKeys = map[string]bool{"keys.font_size": true}

// parseINIKeys is parseINI but returns the problems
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
		// ParseFloat takes "nan" and "inf". NaN passes every range check.
		if f, err := strconv.ParseFloat(val, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			*dst = f
		} else {
			bad("a number (use a dot: 0.8)", *dst)
		}
	}
	setWord := func(dst *string) { *dst = strings.ToLower(val) }
	setButton := func(dst *string) { *dst = canonButton(strings.ToLower(val)) }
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

		// Strip inline comments (but not inside values; no values contain #)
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
			case "layout":
				setWord(&cfg.Keys.Layout)
			case "accents":
				setWord(&cfg.Keys.Accents)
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
			case "mode_hold_ms":
				setInt(&cfg.Gamepad.ModeHoldMs)
			case "swap_xy":
				setWord(&cfg.Gamepad.SwapXY)
			case "swap_ab":
				setWord(&cfg.Gamepad.SwapAB)
			case "controller":
				setWord(&cfg.Gamepad.Controller)
			case "mouse_stick":
				setWord(&cfg.Gamepad.MouseStick)
			case "toggle_combo":
				cfg.Gamepad.ToggleCombo = canonCombo(val)
			case "combo_period_ms":
				setInt(&cfg.Gamepad.ComboPeriodMs)
			default:
				skip()
			}
		case "gamepad.buttons":
			switch key {
			case "press":
				setButton(&cfg.Gamepad.Buttons.Press)
			case "close":
				setButton(&cfg.Gamepad.Buttons.Close)
			case "backspace":
				setButton(&cfg.Gamepad.Buttons.Backspace)
			case "space":
				setButton(&cfg.Gamepad.Buttons.Space)
			case "shift":
				setButton(&cfg.Gamepad.Buttons.Shift)
			case "enter":
				setButton(&cfg.Gamepad.Buttons.Enter)
			case "left_click":
				setButton(&cfg.Gamepad.Buttons.LeftClick)
			case "right_click":
				setButton(&cfg.Gamepad.Buttons.RightClick)
			case "position_toggle":
				setButton(&cfg.Gamepad.Buttons.PositionToggle)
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
// Used for initial config creation; comments help users understand each setting.
func writeINI(w io.Writer, cfg Config) error {
	var b strings.Builder
	kv := func(key, val string) string { return key + " = " + val }
	kvf := func(key string, val any) string { return fmt.Sprintf("%s = %v", key, val) }
	line := func(s, comment string) string { return fmt.Sprintf("%-29s# %s\n", s, comment) }

	b.WriteString("# gamepad-osk configuration\n\n")

	b.WriteString("[theme]\n")
	b.WriteString(line(kv("name", cfg.Theme.Name), "theme name (--help lists them); saved when changed on the keyboard"))
	b.WriteString(line(kv("key_style", cfg.Theme.KeyStyle), "square or rounded"))
	b.WriteString(line(kv("key_shadow", strconv.FormatBool(cfg.Theme.KeyShadow)), "drop shadow under keys"))
	b.WriteString("# key_hints: pad (the pad's own icons), pad_color, generic, text (names) or off\n")
	b.WriteString(line(kv("key_hints", cfg.Theme.KeyHints), "button hints on Backspace, Space, Enter, Shift and Caps"))
	b.WriteString(line(kv("legend", strconv.FormatBool(cfg.Theme.Legend)), "lines under the keys for the other buttons, styled like key_hints"))
	b.WriteString("\n")

	b.WriteString("[window]\n")
	b.WriteString(line(kv("position", cfg.Window.Position), "bottom or top (saved when changed on the keyboard)"))
	b.WriteString(line(kvf("margin", cfg.Window.Margin), "pixels from screen edge (0-10000)"))
	b.WriteString(line(kv("opacity", strconv.FormatFloat(cfg.Window.Opacity, 'f', -1, 64)), "0.5-1.0 (1.0 = fully opaque)"))
	b.WriteString(line(kv("panel_avoid", strconv.FormatBool(cfg.Window.PanelAvoid)), "Wayland: respect panel spacing (false = always screen edge)"))
	b.WriteString("\n")

	b.WriteString("[keys]\n")
	b.WriteString(line(kvf("unit_size", cfg.Keys.UnitSize), "0 = auto-scale, or fixed pixel size (40-1000)"))
	b.WriteString(line(kvf("padding", cfg.Keys.Padding), "pixels between keys (0-20)"))
	b.WriteString(line(kvf("scale", cfg.Keys.Scale), "percentage of screen width (30-100)"))
	b.WriteString(line(kvf("repeat_delay_ms", cfg.Keys.RepeatDelayMs), "ms before key repeat starts (200-2000)"))
	b.WriteString(line(kvf("repeat_rate_ms", cfg.Keys.RepeatRateMs), "ms between repeats (20-500)"))
	b.WriteString(line(kvf("follow_caps_lock", cfg.Keys.FollowCapsLock), "follow a physical Caps Lock (false = send letters as shown)"))
	b.WriteString(line(kv("layout", cfg.Keys.Layout), "us, gb, de or fr; set the desktop to the same layout"))
	b.WriteString(line(kv("accents", cfg.Keys.Accents), "auto (as text where the desktop can) or codes (always Ctrl+Shift+U)"))
	b.WriteString("\n")

	b.WriteString("[gamepad]\n")
	b.WriteString("# driver fixes per pad: auto (suits almost every pad), true (always) or false (never)\n")
	b.WriteString(line(kv("swap_xy", cfg.Gamepad.SwapXY), "auto trades x and y on Xbox pads (xpad, xpadneo, xone, Xbox names)"))
	b.WriteString(line(kv("swap_ab", cfg.Gamepad.SwapAB), "auto trades a and b on the Switch 2 Pro (hid-nintendo) only"))
	b.WriteString("# your choices\n")
	b.WriteString(line(kv("device", cfg.Gamepad.Device), "empty = auto-detect, or /dev/input/eventX"))
	b.WriteString(line(kvf("grab", cfg.Gamepad.Grab), "grab device when visible (prevents input bleed to game)"))
	b.WriteString(line(kv("deadzone", strconv.FormatFloat(cfg.Gamepad.Deadzone, 'f', -1, 64)), "stick deadzone (0.05-0.65)"))
	b.WriteString(line(kvf("nav_curve", cfg.Gamepad.NavCurve), "0-100, a small nav stick tilt repeats slower (0 = off)"))
	b.WriteString(line(kvf("long_press_ms", cfg.Gamepad.LongPressMs), "ms to hold for the accent popup or a lone Super (200-2000)"))
	b.WriteString(line(kvf("mode_hold_ms", cfg.Gamepad.ModeHoldMs), "hold ms: Theme for settings, close for mouse mode and out of Pad Test (2000-5000)"))
	b.WriteString("# controller: auto (first-party pads by ID, else generic), xbox, xbox360, playstation,\n")
	b.WriteString("#   ps4, ps3, nintendo, 8bitdo or generic\n")
	b.WriteString(line(kv("controller", cfg.Gamepad.Controller), "button names on the keyboard"))
	b.WriteString(line(kv("mouse_stick", cfg.Gamepad.MouseStick), "left or right; nav uses the other stick"))
	b.WriteString(line(kv("toggle_combo", cfg.Gamepad.ToggleCombo), "built-in show/hide combo (empty = disabled, use --toggle/evsieve)"))
	b.WriteString("                             # format: button+button (2-4 buttons, + separated)\n")
	b.WriteString("                             # buttons: a, b, x, y, lb, rb, lt, rt, l3, r3, start, select, guide,\n")
	b.WriteString("                             #          up, down, left, right (or dpad_up, dpad_down, etc.)\n")
	b.WriteString("                             # examples: guide+a, l3+r3, select+start, select+start+lb+rb\n")
	b.WriteString(line(kvf("combo_period_ms", cfg.Gamepad.ComboPeriodMs), "ms window for all combo buttons to be held (50-2000)"))
	b.WriteString("\n")

	b.WriteString("[gamepad.buttons]\n")
	b.WriteString("# button names: a, b, x, y, lb, rb, lt, rt, start, select\n")
	b.WriteString("# a, b, x, y are places: bottom, right, left, top. Confirm right: press = b, close = a\n")
	b.WriteString("# one action per button: if two actions share a button, all buttons use the defaults\n")
	b.WriteString("# stick clicks are fixed: the mouse stick's click is left click, the other's is Caps Lock\n")
	b.WriteString("# mouse mode adds fixed ones: a left click, x right click, y back (shift + y forward), the other stick's click middle click\n")
	b.WriteString("# with [mouse] enabled = false, the click buttons and the mouse stick's click are free\n")
	b.WriteString(line(kv("press", cfg.Gamepad.Buttons.Press), "press highlighted key"))
	b.WriteString(line(kv("close", cfg.Gamepad.Buttons.Close), "tap: close (daemon mode: hide), or leave mouse mode; hold: mouse mode"))
	b.WriteString(line(kv("backspace", cfg.Gamepad.Buttons.Backspace), "backspace"))
	b.WriteString(line(kv("space", cfg.Gamepad.Buttons.Space), "space"))
	b.WriteString(line(kv("shift", cfg.Gamepad.Buttons.Shift), "shift (hold)"))
	b.WriteString(line(kv("enter", cfg.Gamepad.Buttons.Enter), "enter"))
	b.WriteString(line(kv("left_click", cfg.Gamepad.Buttons.LeftClick), "left mouse button (hold to drag)"))
	b.WriteString(line(kv("right_click", cfg.Gamepad.Buttons.RightClick), "right mouse button"))
	b.WriteString(line(kv("position_toggle", cfg.Gamepad.Buttons.PositionToggle), "toggle keyboard top/bottom (empty = disabled)"))
	b.WriteString("\n")

	b.WriteString("[mouse]\n")
	b.WriteString(line(kvf("enabled", cfg.Mouse.Enabled), "the mouse: cursor on mouse_stick, the clicks, mouse mode"))
	b.WriteString(line(kvf("sensitivity", cfg.Mouse.Sensitivity), "1-50, higher = faster cursor (Shift+up/down adjusts live and saves)"))
	b.WriteString(line(kvf("curve", cfg.Mouse.Curve), "0-100, a small tilt moves the cursor slower (0 = off)"))

	_, err := io.WriteString(w, b.String())
	return err
}

// migrateFromTOML converts a TOML config file to INI format.
// TOML key=value is a superset of INI; just strip quotes from string values.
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

		// key = value: strip quotes from value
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

	log.Printf("Migrated %s to %s; the old file is now %s", tomlPath, newPath, bakPath)
	return nil
}

var sudoHomeResolved string // cached sudo-aware home dir (log once)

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

func UserConfigPath() string {
	return filepath.Join(configDir(), "config")
}

// legacyConfigPath returns the old TOML config path for migration.
func legacyConfigPath() string {
	return filepath.Join(configDir(), "config.toml")
}

// Read-only config paths after the user config. Not the working
// directory: a stray file there would be read and copied.
// A variable so tests can replace it.
var configSearchPaths = func() []string {
	paths := []string{"/etc/gamepad-osk/config"}
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), "config"))
	}
	return paths
}

var configSource struct {
	Path     string // empty: defaults used
	FromFlag bool   // from --config
}

// LoadConfig reads the config, creating the user config on first run
func LoadConfig(overridePath string) Config {
	return loadConfig(overridePath, true)
}

// ReadConfig is LoadConfig without writing any file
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

	// Priority: user config > system config > next to binary.
	// --config reads only that file
	paths := []string{overridePath}
	if overridePath == "" {
		paths = append([]string{userPath}, configSearchPaths()...)
	}

	// Saves go to the --config file even if reading it fails
	configSource.Path, configSource.FromFlag = overridePath, overridePath != ""
	themeFileNotes = loadCustomThemes(themesDir(savePath()))
	for _, n := range themeFileNotes {
		log.Printf("Warning: %s", n) //nolint:gosec // G706: a file in the user's config folder
	}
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

	if bottomMarginCompat(&cfg) {
		log.Printf("Warning: margin and bottom_margin are both set; using margin = %d. Remove bottom_margin.", cfg.Window.Margin)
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
					configSource.Path = userPath // the copy is the file from now on: saves and the settings window use it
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

// saveValue sets one key in the saved config file and keeps the
// other lines as they are
func saveValue(section, key, value string) {
	if path, err := saveValues([]configChange{{section, key, value}}, false); err != nil {
		saveFailed(path, err)
	}
}

// writeConfig is writeConfigFile; tests swap it to count or fail writes
var writeConfig = writeConfigFile

// savePath is the file saves go to: the --config file, else the user config
func savePath() string {
	if configSource.FromFlag {
		return configSource.Path
	}
	return UserConfigPath()
}

// saveValues sets every key in one write of the saved config file, keeping
// the other lines as they are. All or nothing: on an error nothing is written.
// checked also refuses changes that break a config rule the file kept.
// Returns the file's path.
func saveValues(changes []configChange, checked bool) (string, error) {
	f, err := readSaveFile(savePath(), "")
	if err != nil {
		return f.path, err
	}
	return f.path, saveValuesTo(f, changes, checked)
}

// bottomMarginCompat moves the old bottom_margin to margin. True when both
// are set (margin wins).
func bottomMarginCompat(cfg *Config) bool {
	if cfg.Window.BottomMargin == 0 {
		return false
	}
	if cfg.Window.Margin == 0 {
		cfg.Window.Margin = cfg.Window.BottomMargin
		return false
	}
	return true
}

// configFile is the file loadConfig reads: the user file, else the first
// system or binary-side file there is; "" for none. It creates nothing.
func configFile() string {
	for _, p := range append([]string{UserConfigPath()}, configSearchPaths()...) {
		if _, err := os.Stat(p); err == nil { //nolint:gosec // G703: config paths are trusted
			return p
		}
	}
	return ""
}

// saveFile is a config file read once for a Save: the text the write edits
// and the values a conflict check compares, so both are the same bytes
type saveFile struct {
	path    string // where the save goes
	data    []byte // the text it edits
	cfg     Config // data over the defaults
	created bool   // path does not exist: data is the load file's or the defaults
}

// readSaveFile reads the save file. When it does not exist yet, the load
// file stands in (a first save keeps the system file's settings), else the
// defaults. Nothing is created here.
func readSaveFile(save, load string) (saveFile, error) {
	f := saveFile{path: save}
	data, err := os.ReadFile(save) //nolint:gosec // G304: the config path
	if err != nil && !os.IsNotExist(err) {
		return f, err
	}
	if err != nil {
		f.created, data = true, nil
		if load != "" && load != save {
			if d, lerr := os.ReadFile(load); lerr == nil { //nolint:gosec // G304: the config path
				data = d
			}
		}
		if data == nil {
			var b strings.Builder
			if err := writeINI(&b, DefaultConfig()); err != nil {
				return f, err
			}
			data = []byte(b.String())
		}
	}
	f.data, f.cfg = data, DefaultConfig()
	if _, err := parseINIKeys(strings.NewReader(string(data)), &f.cfg); err != nil {
		log.Printf("Warning: error parsing %s: %v", f.path, err) //nolint:gosec // G706: log format from our code
	}
	bottomMarginCompat(&f.cfg)
	return f, nil
}

// saveValuesTo writes the changes into f's text at f's path in one write.
// All or nothing. Only the user config's folder is created.
func saveValuesTo(f saveFile, changes []configChange, checked bool) error {
	if f.path == UserConfigPath() {
		if err := mkdirOwned(filepath.Dir(f.path)); err != nil {
			return err
		}
	}
	edited := f.data
	for _, ch := range changes {
		edited = setINIValue(edited, ch.section, ch.key, ch.value)
	}
	if err := checkINIEdit(f.data, edited, changes); err != nil {
		return err
	}
	if checked {
		if issues := newIssues(parseINIBytes(f.data), parseINIBytes(edited)); len(issues) > 0 {
			return errors.New(strings.Join(issues, "; "))
		}
	}
	if err := writeConfig(f.path, edited); err != nil {
		return err
	}
	if f.created {
		ownBySudoUser(f.path)
	}
	return nil
}

// writeConfigFile writes a temp file and renames it, so a crash leaves
// the old or new file. Follows symlinks, keeps mode and owner, skips
// read-only files, and writes in place if the folder is not writable.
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
			_ = os.Remove(name)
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

// checkINIEdit checks that the edited file loads to the old settings
// plus the new values, with the same notes on every other key.
// If not, nothing is written.
func checkINIEdit(old, edited []byte, changes []configChange) error {
	want := DefaultConfig()
	wantNotes, err := parseINIKeys(strings.NewReader(string(old)), &want)
	if err != nil {
		return err
	}
	var set strings.Builder
	keys := map[string]bool{}
	for _, ch := range changes {
		set.WriteString("[" + ch.section + "]\n" + ch.key + " = " + ch.value + "\n")
		keys[ch.section+"."+ch.key] = true
	}
	if _, err := parseINIKeys(strings.NewReader(set.String()), &want); err != nil {
		return err
	}
	got := DefaultConfig()
	gotNotes, err := parseINIKeys(strings.NewReader(string(edited)), &got)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(got, want) || !slices.Equal(otherNotes(gotNotes, keys), otherNotes(wantNotes, keys)) {
		names := slices.Sorted(maps.Keys(keys))
		return fmt.Errorf("could not change %s without touching other settings, file left as is", strings.Join(names, ", "))
	}
	return nil
}

// parseINIBytes reads a config file's text over the defaults
func parseINIBytes(data []byte) Config {
	cfg := DefaultConfig()
	_, _ = parseINIKeys(strings.NewReader(string(data)), &cfg)
	return cfg
}

// otherNotes returns the messages of notes not about keys. Line numbers are left out.
// An added line moves the ones below it.
func otherNotes(notes []iniNote, keys map[string]bool) []string {
	var out []string
	for _, n := range notes {
		if !keys[n.Key] {
			out = append(out, n.Msg)
		}
	}
	return out
}

// setINIValue sets section.key on the last matching line (the one parseINI uses), keeping its
// indent, quotes and inline comment. A missing key goes after the section's
// last key, a missing section at the end.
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

// replaceINIValue swaps the value in one line, keeping quotes and comment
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

// saveWarned makes a failed save warn once
var saveWarned bool

func saveFailed(path string, err error) {
	if !saveWarned {
		log.Printf("Warning: cannot save to %s: %v (changes last until exit)", path, err) //nolint:gosec // G706: path from our config search
		saveWarned = true
	}
}

// checkConfigFlag returns the absolute path of a --config file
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

// pathErr drops the op and path, which the caller names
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

// Under sudo, files created in the real user's home go to that user,
// so a sudo run never leaves root-owned files the user can't save to.
// Variables so tests can fake root.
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

// sudoOwner returns the sudo user when running as root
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

// ownBySudoUser gives a new path to the sudo user if it is in their home
func ownBySudoUser(path string) {
	uid, gid, home, ok := sudoOwner()
	if !ok || !strings.HasPrefix(path, home+string(filepath.Separator)) {
		return
	}
	if err := lchown(path, uid, gid); err != nil {
		log.Printf("Warning: cannot give %s to the sudo user: %v", path, err) //nolint:gosec // G706: path from our config search
	}
}

// mkdirOwned is MkdirAll that gives new folders to the sudo user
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

// knownSections lists the valid INI section headers.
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

// configRule is one config check, used by checkConfig and ValidateConfig
type configRule struct {
	key    string  // the config key, for a rule over one number
	lo, hi float64 // that number's range
	// parts splits a broken rule into its problems, for newIssues; nil = the
	// message's "; " parts
	parts func(c Config) []string
	bad   func(c Config) bool
	msg   func(c Config) string
	fix   func(c *Config, def Config) string // sets the fallback, returns it as text; nil = warn only
}

// Below half the keys cannot be read, and the keyboard still takes the controller
const minOpacity = 0.5

// Ends that would lock out the pad: at 0 stick drift moves the focus, at 1
// the sticks never move it. Under 200 ms a tap reads as a long press.
const (
	minDeadzone = 0.05
	maxDeadzone = 0.65
)

func outside[T int | float64](v, lo, hi T) bool { return v < lo || v > hi }

// rangeRule checks an int in [lo, hi], the fix is the default
func rangeRule(name string, lo, hi int, get func(*Config) *int) configRule {
	return configRule{key: name, lo: float64(lo), hi: float64(hi),
		bad: func(c Config) bool { return outside(*get(&c), lo, hi) },
		msg: func(c Config) string { return fmt.Sprintf("%s %d out of range [%d,%d]", name, *get(&c), lo, hi) },
		fix: func(c *Config, def Config) string { *get(c) = *get(&def); return strconv.Itoa(*get(c)) },
	}
}

// clampRule is rangeRule with the value clamped, for a setting where the
// nearest allowed value is what the user meant
func clampRule(name string, lo, hi int, get func(*Config) *int) configRule {
	r := rangeRule(name, lo, hi, get)
	r.fix = func(c *Config, _ Config) string { *get(c) = min(max(*get(c), lo), hi); return strconv.Itoa(*get(c)) }
	return r
}

// swapRule checks auto, true or false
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

// buttonRule checks a button name, empty only where it means disabled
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
			return fmt.Sprintf("%s = %q is not a button (a, b, x, y, lb, rb, lt, rt, start or select; docs/configuration.md lists other names)", name, *get(&c))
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
	{key: "opacity", lo: minOpacity, hi: 1,
		bad: func(c Config) bool { return outside(c.Window.Opacity, minOpacity, 1) },
		msg: func(c Config) string {
			return fmt.Sprintf("opacity %.2f out of range [%.1f,1]", c.Window.Opacity, minOpacity)
		},
		// Clamp, not reset. 0.05 means "as clear as allowed".
		fix: func(c *Config, _ Config) string {
			c.Window.Opacity = min(max(c.Window.Opacity, minOpacity), 1)
			return strconv.FormatFloat(c.Window.Opacity, 'f', -1, 64)
		},
	},
	{
		key: "unit_size", lo: 0, hi: maxUnitSize,
		bad: func(c Config) bool {
			u := c.Keys.UnitSize
			return u != 0 && (u < minUnitSize || u > maxUnitSize)
		},
		msg: func(c Config) string {
			return fmt.Sprintf("unit_size %d out of range: 0 (auto) or [%d,%d]", c.Keys.UnitSize, minUnitSize, maxUnitSize)
		},
		// A small fixed size means "as small as allowed"; a negative one is a typo: auto
		fix: func(c *Config, def Config) string {
			if c.Keys.UnitSize < 0 {
				c.Keys.UnitSize = def.Keys.UnitSize
			} else {
				c.Keys.UnitSize = min(max(c.Keys.UnitSize, minUnitSize), maxUnitSize)
			}
			return strconv.Itoa(c.Keys.UnitSize)
		},
	},
	clampRule("padding", 0, 20, func(c *Config) *int { return &c.Keys.Padding }),
	rangeRule("scale", 30, 100, func(c *Config) *int { return &c.Keys.Scale }),
	clampRule("repeat_delay_ms", 200, 2000, func(c *Config) *int { return &c.Keys.RepeatDelayMs }),
	rangeRule("repeat_rate_ms", 20, 500, func(c *Config) *int { return &c.Keys.RepeatRateMs }),
	{
		bad: func(c Config) bool { l := c.Keys.Layout; return l != "" && !slices.Contains(layoutNames, l) },
		msg: func(c Config) string {
			return fmt.Sprintf("layout %q is not valid (use us, gb, de or fr)", c.Keys.Layout)
		},
		fix: func(c *Config, def Config) string { c.Keys.Layout = def.Keys.Layout; return c.Keys.Layout },
	},
	{
		bad: func(c Config) bool { a := c.Keys.Accents; return a != "" && a != "auto" && a != "codes" },
		msg: func(c Config) string {
			return fmt.Sprintf("accents %q is not valid (use auto or codes)", c.Keys.Accents)
		},
		fix: func(c *Config, def Config) string {
			c.Keys.Accents = def.Keys.Accents
			return c.Keys.Accents
		},
	},
	{key: "deadzone", lo: minDeadzone, hi: maxDeadzone,
		bad: func(c Config) bool { return outside(c.Gamepad.Deadzone, minDeadzone, maxDeadzone) },
		msg: func(c Config) string {
			return fmt.Sprintf("deadzone %g out of range [%g,%g]", c.Gamepad.Deadzone, minDeadzone, maxDeadzone)
		},
		// Clamp, like opacity: 0 means "as small as allowed"
		fix: func(c *Config, _ Config) string {
			c.Gamepad.Deadzone = min(max(c.Gamepad.Deadzone, minDeadzone), maxDeadzone)
			return strconv.FormatFloat(c.Gamepad.Deadzone, 'f', -1, 64)
		},
	},
	clampRule("long_press_ms", 200, 2000, func(c *Config) *int { return &c.Gamepad.LongPressMs }),
	clampRule("mode_hold_ms", 2000, 5000, func(c *Config) *int { return &c.Gamepad.ModeHoldMs }),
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
		// Unknown which action was meant, so put back all buttons
		parts: clashParts,
		bad:   func(c Config) bool { return len(buttonClashes(c)) > 0 },
		msg:   func(c Config) string { return strings.Join(buttonClashes(c), "; ") },
		fix: func(c *Config, def Config) string {
			c.Gamepad.Buttons = def.Gamepad.Buttons
			return "the default buttons for every action (" + buttonList(def.Gamepad.Buttons) + ")"
		},
	},
	rangeRule("sensitivity", 1, 50, func(c *Config) *int { return &c.Mouse.Sensitivity }),
	rangeRule("curve", 0, 100, func(c *Config) *int { return &c.Mouse.Curve }),
	rangeRule("nav_curve", 0, 100, func(c *Config) *int { return &c.Gamepad.NavCurve }),
}

func buttonList(b ButtonsConfig) string {
	return fmt.Sprintf("press = %s, close = %s, backspace = %s, space = %s, shift = %s, "+
		"enter = %s, left_click = %s, right_click = %s, position_toggle = %s",
		b.Press, b.Close, b.Backspace, b.Space, b.Shift, b.Enter, b.LeftClick, b.RightClick, b.PositionToggle)
}

// buttonClashes lists buttons given to two actions. l3 and r3 are
// taken by Caps Lock and left click, so an action there never fires.
// With the mouse off, the clicks take no button.
func buttonClashes(c Config) []string {
	owner := map[string]string{}
	var out []string
	for _, u := range buttonUses(c) {
		if prev, ok := owner[u.button]; ok {
			out = append(out, fmt.Sprintf("%s and %s are both on %s", prev, u.name, u.button))
			continue
		}
		owner[u.button] = u.name
	}
	return out
}

type buttonUse struct{ name, button string }

// buttonUses lists who takes which button: the stick clicks first, then
// the actions in order. Actions with no button, and the clicks with the
// mouse off, take none.
func buttonUses(c Config) []buttonUse {
	b := c.Gamepad.Buttons
	caps, mouse := "l3", "r3"
	if c.Gamepad.MouseStick == "left" {
		caps, mouse = "r3", "l3"
	}
	uses := []buttonUse{{"Caps Lock (stick click)", caps}}
	if c.Mouse.Enabled {
		uses = append(uses, buttonUse{"left click (stick click)", mouse})
	}
	for _, a := range []struct {
		name, button string
		click        bool
	}{
		{"press", b.Press, false}, {"close", b.Close, false}, {"backspace", b.Backspace, false},
		{"space", b.Space, false}, {"shift", b.Shift, false}, {"enter", b.Enter, false},
		{"left_click", b.LeftClick, true}, {"right_click", b.RightClick, true},
		{"position_toggle", b.PositionToggle, false},
	} {
		if a.button != "" && (!a.click || c.Mouse.Enabled) {
			uses = append(uses, buttonUse{a.name, a.button})
		}
	}
	return uses
}

// clashParts names every user of a shared button, one part each, so a
// save that only takes users off a shared button adds no part
func clashParts(c Config) []string {
	users := map[string][]string{}
	for _, u := range buttonUses(c) {
		users[u.button] = append(users[u.button], u.name)
	}
	var out []string
	for button, names := range users {
		if len(names) > 1 {
			for _, n := range names {
				out = append(out, n+" on "+button)
			}
		}
	}
	return out
}

// ruleRange is the range a config rule allows for key
func ruleRange(key string) (lo, hi float64) {
	for _, r := range configRules {
		if r.key == key {
			return r.lo, r.hi
		}
	}
	panic("no range rule for " + key)
}

// newIssues lists the rules after breaks with a problem before did not
// have. A rule broken in both is compared problem by problem, so a second
// button clash is new even when the file had one.
func newIssues(before, after Config) []string {
	var issues []string
	for _, r := range configRules {
		if !r.bad(after) {
			continue
		}
		if !r.bad(before) || !subset(ruleParts(r, after), ruleParts(r, before)) {
			issues = append(issues, r.msg(after))
		}
	}
	return issues
}

func ruleParts(r configRule, c Config) []string {
	if r.parts != nil {
		return r.parts(c)
	}
	return strings.Split(r.msg(c), "; ")
}

func subset(a, b []string) bool {
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

// checkConfig lists human-readable config issues without changing cfg.
// --setup uses it to report problems before the first start.
func checkConfig(cfg Config) []string {
	var issues []string
	for _, r := range configRules {
		if r.bad(cfg) {
			issues = append(issues, r.msg(cfg))
		}
	}
	return issues
}

// ValidateConfig logs every broken rule and applies the fixes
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

// validController accepts auto, a profile ID or empty
func validController(id string) bool {
	if id == "" || id == ProfileAuto {
		return true
	}
	_, ok := ControllerProfiles[id]
	return ok
}
