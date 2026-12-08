package main

import "strings"

// ControllerProfile names a family's buttons. Config names are positional,
// as on Xbox: a = bottom, b = right, x = left, y = top. Only shown names change.
type ControllerProfile struct {
	ID   string // config value: xbox, xbox360, playstation, ps4, ps3, nintendo, 8bitdo, generic
	Name string // for the log

	Labels map[string]string
	// Chip colors, missing = neutral
	Colors map[string]Color
	// Icons by button, where the label's icon belongs to another family
	Icons map[string]string
}

const (
	ProfileAuto        = "auto"
	ProfileXbox        = "xbox"
	ProfileXbox360     = "xbox360"
	ProfilePlayStation = "playstation"
	ProfilePS4         = "ps4"
	ProfilePS3         = "ps3"
	ProfileNintendo    = "nintendo"
	Profile8BitDo      = "8bitdo"
	ProfileGeneric     = "generic"
)

// Face button colors, the same for every generation
var (
	xboxColors = map[string]Color{
		"a": c(16, 140, 64), "b": c(214, 40, 40), "x": c(0, 110, 220), "y": c(232, 170, 0),
	}
	playStationColors = map[string]Color{
		"a": c(90, 140, 220), "b": c(225, 75, 85), "x": c(210, 90, 190), "y": c(30, 170, 140),
	}
)

// Selectable profiles. Older generations differ only in Select and Start.
var ControllerProfiles = map[string]ControllerProfile{
	ProfileXbox: {
		ID: ProfileXbox, Name: "Xbox",
		Labels: map[string]string{
			"a": "A", "b": "B", "x": "X", "y": "Y",
			"lb": "LB", "rb": "RB", "lt": "LT", "rt": "RT",
			"l3": "LSB", "r3": "RSB", "select": "View", "start": "Menu", "guide": "Xbox",
		},
		Colors: xboxColors,
	},
	ProfileXbox360: {
		// also the original Xbox
		ID: ProfileXbox360, Name: "Xbox 360",
		Labels: map[string]string{
			"a": "A", "b": "B", "x": "X", "y": "Y",
			"lb": "LB", "rb": "RB", "lt": "LT", "rt": "RT",
			"l3": "LSB", "r3": "RSB", "select": "Back", "start": "Start", "guide": "Xbox",
		},
		Colors: xboxColors,
	},
	ProfilePlayStation: {
		// DualSense and DualSense Edge
		ID: ProfilePlayStation, Name: "PlayStation",
		Labels: map[string]string{
			"a": "✕", "b": "○", "x": "□", "y": "△",
			"lb": "L1", "rb": "R1", "lt": "L2", "rt": "R2",
			"l3": "L3", "r3": "R3", "select": "Create", "start": "Options", "guide": "PS",
		},
		Colors: playStationColors,
	},
	ProfilePS4: {
		ID: ProfilePS4, Name: "PlayStation 4",
		Labels: map[string]string{
			"a": "✕", "b": "○", "x": "□", "y": "△",
			"lb": "L1", "rb": "R1", "lt": "L2", "rt": "R2",
			"l3": "L3", "r3": "R3", "select": "Share", "start": "Options", "guide": "PS",
		},
		Colors: playStationColors,
	},
	ProfilePS3: {
		ID: ProfilePS3, Name: "PlayStation 3",
		Labels: map[string]string{
			"a": "✕", "b": "○", "x": "□", "y": "△",
			"lb": "L1", "rb": "R1", "lt": "L2", "rt": "R2",
			"l3": "L3", "r3": "R3", "select": "Select", "start": "Start", "guide": "PS",
		},
		Colors: playStationColors,
	},
	Profile8BitDo: {
		// 8BitDo Ultimate family: Xbox positions (A bottom, B right),
		// Nintendo-style − + and Home. Confirm on the right: press = b, close = a.
		ID: Profile8BitDo, Name: "8BitDo",
		Labels: map[string]string{
			"a": "A", "b": "B", "x": "X", "y": "Y",
			"lb": "LB", "rb": "RB", "lt": "LT", "rt": "RT",
			"l3": "L3", "r3": "R3", "select": "−", "start": "+", "guide": "Home",
		},
		Icons: map[string]string{"l3": "\u21ba", "r3": "\u21bb"}, // printed L3, but not the PlayStation ring
	},
	ProfileNintendo: {
		// Nintendo prints B at the bottom and A on the right.
		ID: ProfileNintendo, Name: "Nintendo",
		Labels: map[string]string{
			"a": "B", "b": "A", "x": "Y", "y": "X",
			"lb": "L", "rb": "R", "lt": "ZL", "rt": "ZR",
			"l3": "LSB", "r3": "RSB", "select": "−", "start": "+", "guide": "Home",
		},
	},
	ProfileGeneric: {
		ID: ProfileGeneric, Name: "Generic",
		Labels: map[string]string{
			"a": "A", "b": "B", "x": "X", "y": "Y",
			"lb": "LB", "rb": "RB", "lt": "LT", "rt": "RT",
			"l3": "LSB", "r3": "RSB", "select": "Select", "start": "Start", "guide": "Guide",
		},
	},
}

func (p ControllerProfile) Label(button string) string {
	if l, ok := p.Labels[button]; ok {
		return l
	}
	switch button {
	case "up", "dpad_up":
		return "↑"
	case "down", "dpad_down":
		return "↓"
	case "left", "dpad_left":
		return "←"
	case "right", "dpad_right":
		return "→"
	}
	return strings.ToUpper(button)
}

// KeyBadge is what a key shows for its button: the pad's icon, or a name chip
type KeyBadge struct {
	Label string
	Icon  string // Promptfont icon; empty means a chip with Label
	Color Color  // pad_color: the button's color on Xbox and PlayStation
}

// padIcons are Promptfont icons by printed name
var padIcons = map[string]string{
	"A": "\u21d3", "B": "\u21d2", "X": "\u21d0", "Y": "\u21d1",
	"✕": "\u21e3", "○": "\u21e2", "□": "\u21e0", "△": "\u21e1",
	"LB": "\u2198", "RB": "\u2199", "LT": "\u21dc", "RT": "\u21dd",
	"L1": "\u21b0", "R1": "\u21b1", "L2": "\u21b2", "R2": "\u21b3",
	"L": "\u219c", "R": "\u219d", "ZL": "\u219a", "ZR": "\u219b",
	"LSB": "\u21ba", "RSB": "\u21bb", "L3": "\u21ef", "R3": "\u21f0",
	"View": "\u21fa", "Menu": "\u21fb", "Back": "\u21ff", "Start": "\u21f8", "Select": "\u21f7",
	"Share": "\u21e6", "Create": "\u21e6", "Options": "\u21e8", // no Create icon: Share's button
	"−": "\u21fd", "+": "\u21fe",
	"↑": "\u219f", "↓": "\u21a1", "←": "\u219e", "→": "\u21a0",
	"Xbox": "\ue001", "PS": "\ue000", "Home": "\u21f9",
}

// BuildKeyBadges maps keys with a button of their own to what they show
// in profile p, nil for none. Config names are places, so swap_xy and
// swap_ab do not move a badge.
func BuildKeyBadges(cfg GamepadConfig, hints string, p ControllerProfile) map[int]KeyBadge {
	if hints != "pad" && hints != "pad_color" && hints != "text" {
		return nil
	}
	table := padTable(cfg)
	badges := make(map[int]KeyBadge)
	for _, k := range keyButtons(cfg) {
		if k.button == "" {
			continue
		}
		badges[k.code] = buttonBadge(k.button, hints, p, table)
	}
	return badges
}

// buttonBadge is what a positional button shows in profile p
func buttonBadge(button, hints string, p ControllerProfile, table map[string]ButtonInfo) KeyBadge {
	b := KeyBadge{Label: p.Label(button)}
	if hints != "text" {
		b.Icon = padIcons[b.Label]
		if g := table[button].Glyph; g != "" && (b.Icon == "" || p.ID == ProfileGeneric) {
			b.Icon = g
		}
		if ic, ok := p.Icons[button]; ok {
			b.Icon = ic
		}
	}
	if hints == "pad_color" {
		b.Color = p.Colors[button]
	}
	return b
}

func GetControllerProfile(id string) ControllerProfile {
	if p, ok := ControllerProfiles[strings.ToLower(id)]; ok {
		return p
	}
	return ControllerProfiles[ProfileGeneric]
}

// knownPads maps first-party vendor:product IDs to a family. Others are
// generic, since a name, vendor or driver alone does not say what the
// buttons print. controller = in the config overrides it.
var knownPads = map[string]string{
	// Xbox and 360 (wired, wireless, receivers) print Back and Start;
	// One, Elite, Adaptive and Series print View and Menu.
	"045e:0202": ProfileXbox360, "045e:0285": ProfileXbox360, "045e:0287": ProfileXbox360,
	"045e:0288": ProfileXbox360, "045e:0289": ProfileXbox360, "045e:028e": ProfileXbox360,
	"045e:028f": ProfileXbox360, "045e:0291": ProfileXbox360, "045e:02a1": ProfileXbox360,
	"045e:02a9": ProfileXbox360, "045e:0719": ProfileXbox360,
	"045e:02d1": ProfileXbox, "045e:02dd": ProfileXbox,
	"045e:02e0": ProfileXbox, "045e:02e3": ProfileXbox, "045e:02ea": ProfileXbox,
	"045e:02fd": ProfileXbox, "045e:02ff": ProfileXbox,
	"045e:0b00": ProfileXbox, "045e:0b05": ProfileXbox, "045e:0b0a": ProfileXbox,
	"045e:0b0c": ProfileXbox, "045e:0b12": ProfileXbox, "045e:0b13": ProfileXbox,
	"045e:0b20": ProfileXbox, "045e:0b21": ProfileXbox, "045e:0b22": ProfileXbox,
	// Sony: PS3, PS4 (and its dongle), DualSense, DualSense Edge.
	"054c:0268": ProfilePS3, "054c:05c4": ProfilePS4,
	"054c:09cc": ProfilePS4, "054c:0ba0": ProfilePS4,
	"054c:0ce6": ProfilePlayStation, "054c:0df2": ProfilePlayStation,
	// Nintendo Switch 1: Joy-Con, Pro, charging grip, SNES. The Switch 2 Pro
	// is in labelABPads.
	"057e:2006": ProfileNintendo, "057e:2007": ProfileNintendo,
	"057e:2009": ProfileNintendo, "057e:200e": ProfileNintendo,
	"057e:2017": ProfileNintendo,
}

// labelABPads report A as BTN_SOUTH and B as BTN_EAST by letter, though A is
// on the right: the Switch 2 Pro on hid-nintendo (kernel 7.4 on).
// Joy-Con 2 halves (not full pads) and the Pro on other drivers stay generic.
var labelABPads = map[string]bool{"057e:2069": true}

// reportsABByLabel is swap_ab's auto rule: a and b trade codes to stay
// the bottom and right buttons
func reportsABByLabel(info deviceInfo) bool {
	return info.Driver == "nintendo" && labelABPads[info.Vendor+":"+info.Product]
}

// detectProfile names the family from vendor and product ID. swap_xy has
// its own wider rule, since it changes input.
func detectProfile(info deviceInfo) string {
	if reportsABByLabel(info) {
		return ProfileNintendo
	}
	if p, ok := knownPads[info.Vendor+":"+info.Product]; ok {
		return p
	}
	return ProfileGeneric
}
