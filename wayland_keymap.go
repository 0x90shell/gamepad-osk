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
var (
	keymapCode   = regexp.MustCompile(`<([^>]+)>\s*=\s*(\d+)\s*;`)
	keymapKey    = regexp.MustCompile(`(?s)\bkey\s+<([^>]+)>\s*\{(.*?)\}\s*;`)
	keymapLayout = regexp.MustCompile(`(?:symbols\[[^\]]*\]\s*=|^|,)\s*\[\s*([^,\]\s]*)`)
)

// keymapSymbols returns, for each evdev key, what it types without Shift in each layout of an XKB keymap.
func keymapSymbols(keymap string) map[int][]string {
	codes := map[string]int{}
	for _, m := range keymapCode.FindAllStringSubmatch(keymap, -1) {
		if n, err := strconv.Atoi(m[2]); err == nil {
			codes[m[1]] = n - 8
		}
	}
	keys := map[int][]string{}
	for _, m := range keymapKey.FindAllStringSubmatch(keymap, -1) {
		code, ok := codes[m[1]]
		if !ok {
			continue
		}
		for _, layout := range keymapLayout.FindAllStringSubmatch(m[2], -1) {
			keys[code] = append(keys[code], layout[1])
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
		return len(s) > 0 && s[layout%len(s)] == string(char)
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
