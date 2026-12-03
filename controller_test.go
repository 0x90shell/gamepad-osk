package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestDetectProfile(t *testing.T) {
	tests := []struct {
		name string
		info deviceInfo
		want string
	}{
		{"xbox 360 on xpad", deviceInfo{Name: "Microsoft X-Box 360 pad", Driver: "xpad", Vendor: "045e", Product: "028e"}, ProfileXbox360},
		{"xbox 360 receiver", deviceInfo{Name: "Xbox 360 Wireless Receiver", Driver: "xpad", Vendor: "045e", Product: "0719"}, ProfileXbox360},
		{"xbox series bluetooth", deviceInfo{Name: "Xbox Wireless Controller", Driver: "microsoft", Vendor: "045e", Product: "0b13"}, ProfileXbox},
		{"sunshine xbox", deviceInfo{Name: "Sunshine X-Box One (virtual) pad", Vendor: "045e", Product: "02ea"}, ProfileXbox},
		{"dualsense", deviceInfo{Name: "DualSense Wireless Controller", Driver: "playstation", Vendor: "054c", Product: "0ce6"}, ProfilePlayStation},
		{"ds3 on hid-sony", deviceInfo{Name: "Sony PLAYSTATION(R)3 Controller", Driver: "sony", Vendor: "054c", Product: "0268"}, ProfilePS3},
		{"sunshine ds5", deviceInfo{Name: "Wireless Controller", Vendor: "054c", Product: "0ce6"}, ProfilePlayStation},
		{"switch pro", deviceInfo{Name: "Nintendo Switch Pro Controller", Driver: "nintendo", Vendor: "057e", Product: "2009"}, ProfileNintendo},
		{"snes", deviceInfo{Name: "SNES Controller", Driver: "nintendo", Vendor: "057e", Product: "2017"}, ProfileNintendo},

		// Not certain: generic.
		{"xpad, unknown id", deviceInfo{Name: "Generic X-Box pad", Driver: "xpad", Vendor: "0e6f", Product: "0213"}, ProfileGeneric},
		{"8bitdo on xpad", deviceInfo{Name: "8BitDo Ultimate Wireless", Driver: "xpad", Vendor: "2dc8", Product: "3106"}, ProfileGeneric},
		{"8bitdo bluetooth", deviceInfo{Name: "8BitDo Pro 2", Driver: "hid-generic", Vendor: "2dc8", Product: "6006"}, ProfileGeneric},
		{"horipad s, switch print on xpad", deviceInfo{Name: "HORIPAD S", Driver: "xpad", Vendor: "0f0d", Product: "00dc"}, ProfileGeneric},
		{"hori licensed pad on hid-nintendo", deviceInfo{Name: "HORI Pad", Driver: "nintendo", Vendor: "0f0d", Product: "00f6"}, ProfileGeneric},
		{"pdp by name", deviceInfo{Name: "PDP Faceoff Wired Pro Controller", Driver: "hid-generic", Vendor: "0e6f", Product: "0180"}, ProfileGeneric},
		{"xbox by name only", deviceInfo{Name: "Microsoft X-Box 360 pad 0"}, ProfileGeneric},
		{"sony vendor, not a pad", deviceInfo{Name: "Navigation Controller", Driver: "sony", Vendor: "054c", Product: "042f"}, ProfileGeneric},
		{"sony vendor, third-party", deviceInfo{Name: "STRIKEPAD", Vendor: "054c", Product: "05c5"}, ProfileGeneric},
		{"n64 on hid-nintendo", deviceInfo{Name: "N64 Controller", Driver: "nintendo", Vendor: "057e", Product: "2019"}, ProfileGeneric},
		{"gamecube switch 2", deviceInfo{Name: "GameCube Controller", Driver: "nintendo", Vendor: "057e", Product: "2073"}, ProfileGeneric},
		{"switch 2 pro on hid-nintendo", deviceInfo{Name: "Nintendo Switch 2 Pro Controller", Driver: "nintendo", Vendor: "057e", Product: "2069"}, ProfileNintendo},
		{"switch 2 pro on hid-generic", deviceInfo{Name: "Nintendo Switch 2 Pro Controller", Driver: "hid-generic", Vendor: "057e", Product: "2069"}, ProfileGeneric},
		{"switch 2 pro, uinput", deviceInfo{Name: "Nintendo Switch 2 Pro Controller", Vendor: "057e", Product: "2069"}, ProfileGeneric},
		{"joy-con 2 right on hid-nintendo", deviceInfo{Name: "Nintendo Joy-Con 2 (R)", Driver: "nintendo", Vendor: "057e", Product: "2066"}, ProfileGeneric},
		{"sdl virtual joy-con pair", deviceInfo{Vendor: "057e", Product: "2008"}, ProfileGeneric},
		{"steam virtual pad", deviceInfo{Name: "Steam Virtual Gamepad", Vendor: "28de", Product: "11ff"}, ProfileGeneric},
		{"sunshine generic", deviceInfo{Name: "Sunshine (libvirtualhid) Generic Controller", Vendor: "1209", Product: "0001"}, ProfileGeneric},
		{"vendor only", deviceInfo{Vendor: "045e"}, ProfileGeneric},
		{"product only", deviceInfo{Product: "028e"}, ProfileGeneric},
		{"nothing known", deviceInfo{}, ProfileGeneric},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectProfile(tt.info); got != tt.want {
				t.Errorf("detectProfile(%+v) = %q, want %q", tt.info, got, tt.want)
			}
		})
	}
}

// The known-ID table holds exactly the first-party IDs of the research
// (tier A), less the SDL-only Joy-Con pairs and the Switch 2 pads (the Pro is
// named only on its driver: labelABPads).
func TestKnownPads(t *testing.T) {
	want := map[string][]string{
		ProfileXbox360: {"0202", "0285", "0287", "0288", "0289", "028e", "028f", "0291", "02a1", "02a9", "0719"},
		ProfileXbox: {"02d1", "02dd", "02e0", "02e3", "02ea", "02fd", "02ff",
			"0b00", "0b05", "0b0a", "0b0c", "0b12", "0b13", "0b20", "0b21", "0b22"},
		ProfilePS3:         {"0268"},
		ProfilePS4:         {"05c4", "09cc", "0ba0"},
		ProfilePlayStation: {"0ce6", "0df2"},
		ProfileNintendo:    {"2006", "2007", "2009", "200e", "2017"},
	}
	vendor := map[string]string{ProfileXbox: "045e", ProfileXbox360: "045e", ProfilePlayStation: "054c",
		ProfilePS4: "054c", ProfilePS3: "054c", ProfileNintendo: "057e"}
	n := 0
	for family, products := range want {
		for _, p := range products {
			n++
			id := vendor[family] + ":" + p
			if got := knownPads[id]; got != family {
				t.Errorf("knownPads[%s] = %q, want %q", id, got, family)
			}
		}
	}
	if len(knownPads) != n {
		t.Errorf("knownPads has %d IDs, want %d", len(knownPads), n)
	}
}

// Each pad that connects gets its own profile with controller = auto, and a
// set controller wins over detection.
func TestApplyDeviceProfile(t *testing.T) {
	unknown := deviceInfo{Name: "Generic X-Box pad", Driver: "xpad", Vendor: "0e6f", Product: "0213"}
	for _, tt := range []struct {
		setting string
		pads    []deviceInfo
		want    []string
	}{
		{"auto", []deviceInfo{xpadPad, ds3Pad, unknown}, []string{ProfileXbox360, ProfilePS3, ProfileGeneric}},
		{"", []deviceInfo{ds3Pad}, []string{ProfilePS3}},
		{"nintendo", []deviceInfo{xpadPad, ds3Pad}, []string{ProfileNintendo, ProfileNintendo}},
	} {
		cfg := DefaultConfig()
		cfg.Gamepad.Controller = tt.setting
		gp := NewGamepadReader(cfg)
		for i, pad := range tt.pads {
			gp.applyDevice(pad)
			if got := gp.Profile().ID; got != tt.want[i] {
				t.Errorf("controller=%q, pad %d (%s): profile %q, want %q", tt.setting, i+1, pad.Name, got, tt.want[i])
			}
		}
	}
}

// swap_xy auto keeps its own rule (xpad-family driver, or an Xbox name), wider
// than the profile's: an xpad pad with an unknown ID is swapped and generic.
func TestSwapXYRule(t *testing.T) {
	for _, tt := range []struct {
		info deviceInfo
		swap bool
	}{
		{deviceInfo{Driver: "xpad"}, true},
		{deviceInfo{Driver: "xpadneo"}, true},
		{deviceInfo{Driver: "xone"}, true},
		{deviceInfo{Name: "Xbox Wireless Controller"}, true},
		{deviceInfo{Name: "Microsoft X-Box 360 pad"}, true},
		{deviceInfo{Name: "Wireless Controller", Driver: "playstation", Vendor: "054c", Product: "05c4"}, false},
		{deviceInfo{Name: "USB Gamepad", Driver: "hid-generic"}, false},
	} {
		if got := isXpadDriver(tt.info.Driver) || isXboxName(tt.info.Name); got != tt.swap {
			t.Errorf("%+v: swap_xy rule %v, want %v", tt.info, got, tt.swap)
		}
	}
	gp := NewGamepadReader(DefaultConfig())
	gp.applyDevice(deviceInfo{Name: "Generic X-Box pad", Driver: "xpad", Vendor: "0e6f", Product: "0213"})
	if gp.config.Gamepad.SwapXY != "true" || gp.Profile().ID != ProfileGeneric {
		t.Errorf("xpad pad, unknown ID: swap_xy %q, profile %q; want true, generic", gp.config.Gamepad.SwapXY, gp.Profile().ID)
	}
}

// The Switch 2 Pro on hid-nintendo sends A (right) as BTN_SOUTH and B (bottom)
// as BTN_EAST. swap_ab = auto trades the codes of a and b on that pad only, so
// they stay the bottom and right buttons in actions, combos and the press
// button; the glyphs stay with the places; true and false force it on any
// pad; the next pad starts from the setting again.
func TestSwapABRule(t *testing.T) {
	ns2 := deviceInfo{Name: "Nintendo Switch 2 Pro Controller", Driver: "nintendo", Vendor: "057e", Product: "2069"}
	ns1 := deviceInfo{Name: "Nintendo Switch Pro Controller", Driver: "nintendo", Vendor: "057e", Product: "2009"}
	for _, tt := range []struct {
		name    string
		info    deviceInfo
		setting string
		a, b    uint16 // codes of config a and b, in actions and combos
	}{
		{"switch 2 pro", ns2, "auto", BTN_EAST, BTN_SOUTH},
		{"switch 2 pro, empty", ns2, "", BTN_EAST, BTN_SOUTH},
		{"switch 2 pro, false", ns2, "false", BTN_SOUTH, BTN_EAST},
		{"switch 2 pro, no driver", deviceInfo{Name: ns2.Name, Vendor: "057e", Product: "2069"}, "auto", BTN_SOUTH, BTN_EAST},
		{"joy-con 2 right", deviceInfo{Name: "Nintendo Joy-Con 2 (R)", Driver: "nintendo", Vendor: "057e", Product: "2066"}, "auto", BTN_SOUTH, BTN_EAST},
		{"switch 1 pro", ns1, "auto", BTN_SOUTH, BTN_EAST},
		{"switch 1 pro, true", ns1, "true", BTN_EAST, BTN_SOUTH},
		{"xbox, true", xpadPad, "true", BTN_EAST, BTN_SOUTH},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Gamepad.SwapAB = tt.setting
			cfg.Gamepad.ToggleCombo = "a+start"
			cfg.Gamepad.Buttons.Press = "a"
			cfg.Gamepad.Buttons.Close = "b"
			gp := NewGamepadReader(cfg)
			gp.applyDevice(tt.info)
			table := padTable(gp.config.Gamepad)
			if table["a"].EvdevBtn != tt.a || table["b"].EvdevBtn != tt.b {
				t.Errorf("a on %#x, b on %#x; want %#x, %#x", table["a"].EvdevBtn, table["b"].EvdevBtn, tt.a, tt.b)
			}
			if table["a"].Glyph != "\u21a7" || table["b"].Glyph != "\u21a6" {
				t.Errorf("glyphs a %q, b %q; want the bottom and right glyphs", table["a"].Glyph, table["b"].Glyph)
			}
			if gp.pressBtn != tt.a {
				t.Errorf("press button %#x, want %#x", gp.pressBtn, tt.a)
			}
			if got := gp.actionMap.BtnPress[tt.b]; got != ActionClose {
				t.Errorf("code %#x does %v, want close", tt.b, got)
			}
			if len(gp.comboButtons) == 0 || gp.comboButtons[0].BtnCodes[0] != tt.a {
				t.Errorf("combo a on %v, want %#x", gp.comboButtons, tt.a)
			}
		})
	}
	gp := NewGamepadReader(DefaultConfig())
	gp.applyDevice(ns2)
	gp.applyDevice(xpadPad)
	if table := padTable(gp.config.Gamepad); table["a"].EvdevBtn != BTN_SOUTH || gp.config.Gamepad.SwapAB != "auto" {
		t.Errorf("after the Switch 2 pad, an Xbox pad has a on %#x, swap_ab %q; want BTN_SOUTH, auto",
			table["a"].EvdevBtn, gp.config.Gamepad.SwapAB)
	}
}

func TestProfilesHaveAllLabels(t *testing.T) {
	buttons := []string{"a", "b", "x", "y", "lb", "rb", "lt", "rt", "l3", "r3", "select", "start", "guide"}
	for id, p := range ControllerProfiles {
		if p.ID != id {
			t.Errorf("profile %q has ID %q", id, p.ID)
		}
		for _, b := range buttons {
			if p.Labels[b] == "" {
				t.Errorf("profile %q: no label for %q", id, b)
			}
		}
	}
}

func TestProfileLabel(t *testing.T) {
	ps := GetControllerProfile(ProfilePlayStation)
	if got := ps.Label("a"); got != "✕" {
		t.Errorf("playstation a = %q, want ✕", got)
	}
	if got := GetControllerProfile(ProfileNintendo).Label("a"); got != "B" {
		t.Errorf("nintendo a = %q, want B", got)
	}
	if got := ps.Label("dpad_up"); got != "↑" {
		t.Errorf("dpad_up = %q, want ↑", got)
	}
	if got := GetControllerProfile("bogus").ID; got != ProfileGeneric {
		t.Errorf("unknown profile falls back to %q, want generic", got)
	}
	if got := GetControllerProfile("XBOX").ID; got != ProfileXbox {
		t.Errorf("profile lookup is case-sensitive: got %q", got)
	}
}

// A profile only changes names. The input mapping must not depend on it.
func TestActionMapSameForEveryProfile(t *testing.T) {
	build := func(controller string) *GamepadReader {
		cfg := DefaultConfig()
		cfg.Gamepad.Controller = controller
		cfg.Gamepad.SwapXY = "true"
		gp := NewGamepadReader(cfg)
		gp.initButtonMap()
		return gp
	}
	ref := build(ProfileAuto)
	for id := range ControllerProfiles {
		gp := build(id)
		if !reflect.DeepEqual(gp.actionMap, ref.actionMap) {
			t.Errorf("profile %q changes the action map", id)
		}
		if gp.pressBtn != ref.pressBtn || gp.shiftAxis != ref.shiftAxis {
			t.Errorf("profile %q changes press or shift", id)
		}
	}
}

func TestControllerConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Gamepad.Controller != ProfileAuto {
		t.Errorf("default controller = %q, want auto", cfg.Gamepad.Controller)
	}

	if err := parseINI(strings.NewReader("[gamepad]\ncontroller = PlayStation\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Gamepad.Controller != ProfilePlayStation {
		t.Errorf("parsed controller = %q, want playstation", cfg.Gamepad.Controller)
	}

	var buf strings.Builder
	if err := writeINI(&buf, cfg); err != nil {
		t.Fatal(err)
	}
	cfg2 := DefaultConfig()
	if err := parseINI(strings.NewReader(buf.String()), &cfg2); err != nil {
		t.Fatal(err)
	}
	if cfg2.Gamepad.Controller != ProfilePlayStation {
		t.Errorf("round-trip controller = %q, want playstation", cfg2.Gamepad.Controller)
	}

	cfg.Gamepad.Controller = "sega"
	if issues := checkConfig(cfg); !containsSubstr(issues, "controller") {
		t.Errorf("checkConfig did not flag controller: %v", issues)
	}
	ValidateConfig(&cfg)
	if cfg.Gamepad.Controller != ProfileAuto {
		t.Errorf("invalid controller became %q, want auto", cfg.Gamepad.Controller)
	}
}

func containsSubstr(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
