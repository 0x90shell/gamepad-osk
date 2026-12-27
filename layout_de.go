package main

// The German layout, after Philipp Weber's in github.com/TechnikWeber/gamepad-osk (MIT). The key codes are places
// on the keyboard: the desktop's German layout makes the characters, so KEY_Y types z.

func altgr(kd KeyDef, label string) KeyDef {
	kd.AltGrLabel = label
	return kd
}

// The German keyboard has ä, ö, ü and ß as keys
var (
	accentAde = []AccentDef{{"à", 0xe0}, {"á", 0xe1}, {"â", 0xe2}, {"å", 0xe5}, {"ã", 0xe3}, {"æ", 0xe6}}
	accentOde = []AccentDef{{"ò", 0xf2}, {"ó", 0xf3}, {"ô", 0xf4}, {"õ", 0xf5}, {"ø", 0xf8}}
	accentUde = []AccentDef{{"ù", 0xf9}, {"ú", 0xfa}, {"û", 0xfb}}
)

var layoutQWERTZ = [][]KeyDef{
	LayoutQWERTY[0],
	{
		k("^", KEY_GRAVE, "°"), k("1", KEY_1, "!"), altgr(k("2", KEY_2, "\""), "²"),
		altgr(k("3", KEY_3, "§"), "³"), k("4", KEY_4, "$"), k("5", KEY_5, "%"),
		k("6", KEY_6, "&"), altgr(k("7", KEY_7, "/"), "{"), altgr(k("8", KEY_8, "("), "["),
		altgr(k("9", KEY_9, ")"), "]"), altgr(k("0", KEY_0, "="), "}"), altgr(k("ß", KEY_MINUS, "?"), "\\"),
		k("´", KEY_EQUAL, "`"), k("Bksp", KEY_BACKSPACE, 2.0),
	},
	{
		k("Tab", KEY_TAB, 1.5),
		altgr(k("q", KEY_Q, "Q"), "@"), k("w", KEY_W, "W"),
		altgr(k("e", KEY_E, "E", accentE), "€"), k("r", KEY_R, "R"), k("t", KEY_T, "T"),
		k("z", KEY_Y, "Z"), k("u", KEY_U, "U", accentUde),
		k("i", KEY_I, "I", accentI), k("o", KEY_O, "O", accentOde),
		k("p", KEY_P, "P"), k("ü", KEY_LEFTBRACE, "Ü"),
		altgr(k("+", KEY_RIGHTBRACE, "*"), "~"), k("#", KEY_BACKSLASH, 1.5, "'"),
	},
	{
		mod("Caps", KEY_CAPSLOCK, 1.75, "caps"),
		k("a", KEY_A, "A", accentAde), k("s", KEY_S, "S"),
		k("d", KEY_D, "D"), k("f", KEY_F, "F"), k("g", KEY_G, "G"),
		k("h", KEY_H, "H"), k("j", KEY_J, "J"), k("k", KEY_K, "K"),
		k("l", KEY_L, "L"), k("ö", KEY_SEMICOLON, "Ö"),
		k("ä", KEY_APOSTROPHE, "Ä"), k("Enter", KEY_ENTER, 2.25),
	},
	{
		mod("Shift", KEY_LEFTSHIFT, 1.25, "shift"),
		altgr(k("<", KEY_102ND, ">"), "|"),
		k("y", KEY_Z, "Y"), k("x", KEY_X, "X"),
		k("c", KEY_C, "C", accentC), k("v", KEY_V, "V"), k("b", KEY_B, "B"),
		k("n", KEY_N, "N", accentN), altgr(k("m", KEY_M, "M"), "µ"),
		k(",", KEY_COMMA, ";"), k(".", KEY_DOT, ":"), k("-", KEY_SLASH, "_"),
		mod("Shift", KEY_RIGHTSHIFT, 2.75, "shift"),
	},
	{
		mod("Ctrl", KEY_LEFTCTRL, 1.5, "ctrl"),
		mod("Super", KEY_LEFTMETA, 1.25, "meta"),
		mod("Alt", KEY_LEFTALT, 1.25, "alt"),
		k("Space", KEY_SPACE, 5.0),
		mod("AltGr", KEY_RIGHTALT, 1.25, "altgr"),
		k("←", KEY_LEFT, 0.75), k("→", KEY_RIGHT, 0.75), k("↑", KEY_UP, 0.75, "\u27F9"), k("↓", KEY_DOWN, 0.75, "\u27FE"),
		k(themeKeyLabel, 0, 1.75),
	},
}

// layoutFor is the keys for the layout setting
func layoutFor(name string) [][]KeyDef {
	if name == "de" {
		return layoutQWERTZ
	}
	return LayoutQWERTY
}
