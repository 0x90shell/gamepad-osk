package main

import "slices"

// The UK and French layouts, as the desktop's gb and fr. As in layout_de.go, the key codes are places on the keyboard.

var layoutUK = [][]KeyDef{
	LayoutQWERTY[0],
	{
		k("`", KEY_GRAVE, "¬"), k("1", KEY_1, "!"), k("2", KEY_2, "\""),
		k("3", KEY_3, "£"), altgr(k("4", KEY_4, "$"), "€"), k("5", KEY_5, "%"),
		k("6", KEY_6, "^"), k("7", KEY_7, "&"), k("8", KEY_8, "*"),
		k("9", KEY_9, "("), k("0", KEY_0, ")"), k("-", KEY_MINUS, "_"),
		k("=", KEY_EQUAL, "+"), k("Bksp", KEY_BACKSPACE, 2.0),
	},
	{
		k("Tab", KEY_TAB, 1.5),
		k("q", KEY_Q, "Q"), k("w", KEY_W, "W"),
		k("e", KEY_E, "E", accentE), k("r", KEY_R, "R"), k("t", KEY_T, "T"),
		k("y", KEY_Y, "Y"), k("u", KEY_U, "U", accentU),
		k("i", KEY_I, "I", accentI), k("o", KEY_O, "O", accentO),
		k("p", KEY_P, "P"), k("[", KEY_LEFTBRACE, "{"),
		k("]", KEY_RIGHTBRACE, "}"), k("#", KEY_BACKSLASH, 1.5, "~"),
	},
	{
		mod("Caps", KEY_CAPSLOCK, 1.75, "caps"),
		k("a", KEY_A, "A", accentA), k("s", KEY_S, "S", accentS),
		k("d", KEY_D, "D"), k("f", KEY_F, "F"), k("g", KEY_G, "G"),
		k("h", KEY_H, "H"), k("j", KEY_J, "J"), k("k", KEY_K, "K"),
		k("l", KEY_L, "L"), k(";", KEY_SEMICOLON, ":"),
		k("'", KEY_APOSTROPHE, "@"), k("Enter", KEY_ENTER, 2.25),
	},
	{
		mod("Shift", KEY_LEFTSHIFT, 1.25, "shift"),
		k("\\", KEY_102ND, "|"),
		k("z", KEY_Z, "Z"), k("x", KEY_X, "X"),
		k("c", KEY_C, "C", accentC), k("v", KEY_V, "V"), k("b", KEY_B, "B"),
		k("n", KEY_N, "N", accentN), k("m", KEY_M, "M"),
		k(",", KEY_COMMA, "<"), k(".", KEY_DOT, ">"), k("/", KEY_SLASH, "?"),
		mod("Shift", KEY_RIGHTSHIFT, 2.75, "shift"),
	},
	layoutQWERTZ[5],
}

var accentOfr = append(slices.Clip(accentO), AccentDef{"œ", 0x153})

var layoutAZERTY = [][]KeyDef{
	LayoutQWERTY[0],
	{
		k("²", KEY_GRAVE), k("&", KEY_1, "1"), altgr(k("é", KEY_2, "2"), "~"),
		altgr(k("\"", KEY_3, "3"), "#"), altgr(k("'", KEY_4, "4"), "{"), altgr(k("(", KEY_5, "5"), "["),
		altgr(k("-", KEY_6, "6"), "|"), altgr(k("è", KEY_7, "7"), "`"), altgr(k("_", KEY_8, "8"), "\\"),
		altgr(k("ç", KEY_9, "9"), "^"), altgr(k("à", KEY_0, "0"), "@"), altgr(k(")", KEY_MINUS, "°"), "]"),
		altgr(k("=", KEY_EQUAL, "+"), "}"), k("Bksp", KEY_BACKSPACE, 2.0),
	},
	{
		k("Tab", KEY_TAB, 1.5),
		k("a", KEY_Q, "A", accentA), k("z", KEY_W, "Z"),
		altgr(k("e", KEY_E, "E", accentE), "€"), k("r", KEY_R, "R"), k("t", KEY_T, "T"),
		k("y", KEY_Y, "Y"), k("u", KEY_U, "U", accentU),
		k("i", KEY_I, "I", accentI), k("o", KEY_O, "O", accentOfr),
		k("p", KEY_P, "P"), k("^", KEY_LEFTBRACE, "¨"),
		altgr(k("$", KEY_RIGHTBRACE, "£"), "¤"), k("*", KEY_BACKSLASH, 1.5, "µ"),
	},
	{
		mod("Caps", KEY_CAPSLOCK, 1.75, "caps"),
		k("q", KEY_A, "Q"), k("s", KEY_S, "S", accentS),
		k("d", KEY_D, "D"), k("f", KEY_F, "F"), k("g", KEY_G, "G"),
		k("h", KEY_H, "H"), k("j", KEY_J, "J"), k("k", KEY_K, "K"),
		k("l", KEY_L, "L"), k("m", KEY_SEMICOLON, "M"),
		k("ù", KEY_APOSTROPHE, "%"), k("Enter", KEY_ENTER, 2.25),
	},
	{
		mod("Shift", KEY_LEFTSHIFT, 1.25, "shift"),
		k("<", KEY_102ND, ">"),
		k("w", KEY_Z, "W"), k("x", KEY_X, "X"),
		k("c", KEY_C, "C", accentC), k("v", KEY_V, "V"), k("b", KEY_B, "B"),
		k("n", KEY_N, "N", accentN), k(",", KEY_M, "?"),
		k(";", KEY_COMMA, "."), k(":", KEY_DOT, "/"), k("!", KEY_SLASH, "§"),
		mod("Shift", KEY_RIGHTSHIFT, 2.75, "shift"),
	},
	layoutQWERTZ[5],
}

// layoutNames are the values of the layout setting, named as the desktop's
var layoutNames = []string{"us", "gb", "de", "fr"}

// layoutFor is the keys for the layout setting
func layoutFor(name string) [][]KeyDef {
	switch name {
	case "gb":
		return layoutUK
	case "de":
		return layoutQWERTZ
	case "fr":
		return layoutAZERTY
	}
	return LayoutQWERTY
}

// keyOf is the key that types char in a layout, and whether it needs Shift
func keyOf(layout [][]KeyDef, char rune) (code int, shift bool) {
	for _, row := range layout[1:] {
		for _, key := range row {
			switch string(char) {
			case key.Label:
				return key.Code, false
			case key.ShiftLabel:
				return key.Code, true
			}
		}
	}
	return 0, false
}
