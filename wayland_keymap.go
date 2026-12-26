package main

import (
	"regexp"
	"slices"
	"strconv"
)

// The parts of an XKB keymap that say where a letter is, as libxkbcommon writes them:
//
//	<AD06> = 29;
//	key <AD06> { [ y, Y ] };
//	key <AD06> { symbols[1]= [ y, Y ], symbols[2]= [ z, Z ] };
//
// Newer versions write y as 0x79.
var (
	keymapCode   = regexp.MustCompile(`<([^>]+)>\s*=\s*(\d+)\s*;`)
	keymapKey    = regexp.MustCompile(`(?s)\bkey\s+<([^>]+)>\s*\{(.*?)\}\s*;`)
	keymapLayout = regexp.MustCompile(`(?:symbols\[[^\]]*\]\s*=|^|,)\s*\[\s*([^,\]\s]*)`)
)

// keysymRune returns the character of a letter or a hex keysym, 0 for other names.
func keysymRune(name string) rune {
	if n, err := strconv.ParseUint(name, 0, 32); err == nil && len(name) > 1 {
		if n >= 0x1000000 { // a Unicode character
			n -= 0x1000000
		}
		return rune(n) //nolint:gosec // G115: 32 bits, and a wrong one matches no letter
	}
	if len(name) == 1 {
		return rune(name[0])
	}
	return 0
}

// keymapSymbols returns, for each evdev key, what it types without Shift in each layout of an XKB keymap.
func keymapSymbols(keymap string) map[int][]rune {
	codes := map[string]int{}
	for _, m := range keymapCode.FindAllStringSubmatch(keymap, -1) {
		if n, err := strconv.Atoi(m[2]); err == nil {
			codes[m[1]] = n - 8
		}
	}
	keys := map[int][]rune{}
	for _, m := range keymapKey.FindAllStringSubmatch(keymap, -1) {
		code, ok := codes[m[1]]
		if !ok {
			continue
		}
		for _, layout := range keymapLayout.FindAllStringSubmatch(m[2], -1) {
			keys[code] = append(keys[code], keysymRune(layout[1]))
		}
	}
	return keys
}

// keymapKeyFor returns the key that types char. Wayland does not tell which layout is in use, so if two layouts
// have char on different keys, or none has it, it returns usual.
func keymapKeyFor(keymap string, char rune, usual int) int {
	keys := keymapSymbols(keymap)
	codes, layouts := []int{}, 0
	for code, symbols := range keys {
		codes = append(codes, code)
		layouts = max(layouts, len(symbols))
	}
	slices.Sort(codes)
	gives := func(code, layout int) bool { // a key with fewer layouts starts over
		s := keys[code]
		return len(s) > 0 && s[layout%len(s)] == char
	}
	found := 0
	for layout := range layouts {
		key := usual
		if !gives(usual, layout) {
			i := slices.IndexFunc(codes, func(code int) bool { return gives(code, layout) })
			if i < 0 { // such as Russian: apps then look in the other layouts
				continue
			}
			key = codes[i]
		}
		if found != 0 && found != key {
			return usual
		}
		found = key
	}
	if found == 0 {
		return usual
	}
	return found
}
