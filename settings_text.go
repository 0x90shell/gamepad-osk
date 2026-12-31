package main

// Settings window texts: a label per row and a text per value. English only.

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var pageLabels = []string{pageLook: "Look", pageColors: "Colors", pagePad: "Pad & Keys", pageMouse: "Mouse", pageButtons: "Buttons", pageTest: "Pad Test"}

var rowLabels = map[string]string{
	"theme":           "Theme",
	"key_style":       "Key Shape",
	"key_shadow":      "Key Shadow",
	"opacity":         "Opacity",
	"position":        "Position",
	"scale":           "Width",
	"key_hints":       "Button Hints",
	"legend":          "Legend",
	"margin":          "Edge Gap",
	"padding":         "Key Spacing",
	"controller":      "Controller",
	"toggle_combo":    "Show/Hide Combo",
	"mouse":           "Mouse",
	"sensitivity":     "Mouse Speed",
	"curve":           "Mouse Curve",
	"nav_curve":       "Stick Curve",
	"deadzone":        "Stick Dead Zone",
	"long_press_ms":   "Long Press",
	"mode_hold_ms":    "Mode Hold",
	"repeat_delay_ms": "Repeat Delay",
	"repeat_rate_ms":  "Repeat Rate",
	"press":           "Type",
	"close":           "Close",
	"backspace":       "Backspace",
	"space":           "Space",
	"shift":           "Shift",
	"enter":           "Enter",
	"left_click":      "Left Click",
	"right_click":     "Right Click",
	"position_toggle": "Flip View",
	"part":            "Part",
	"pick_color":      "Pick a Color",
	"hue":             "Hue",
	"saturation":      "Saturation",
	"lightness":       "Lightness",
	"fix_contrast":    "Fix Contrast",
	"reset_part":      "Reset Part",
	"delete_theme":    "Delete Theme",
	"slot":            "Custom Slot",
	"layout":          "Key Layout",
}

// rowHelp is the line about the focused row
var rowHelp = map[string]string{
	"theme":           "Sets the colors of the keyboard.",
	"key_style":       "Makes the key corners square or rounded.",
	"key_shadow":      "Puts a shadow under each key.",
	"opacity":         "Sets how solid the keyboard looks. Lower is more see-through.",
	"position":        "Opens the keyboard at the bottom or top of the screen.",
	"scale":           "Sets how much of the screen's width the keyboard fills.",
	"key_hints":       "Shows the pad button on keys that have one, such as Space.",
	"legend":          "Lists what the other buttons do, under the keys. A clock means hold.",
	"margin":          "Sets the gap between the keyboard and the screen's edge.",
	"padding":         "Sets the space between keys.",
	"controller":      "Sets the button names and icons. Auto detects your pad.",
	"toggle_combo":    "Press these together to show or hide the keyboard.",
	"mouse":           "Sets which stick moves the pointer. Off also turns off mouse mode.",
	"sensitivity":     "Sets how fast the pointer moves. Higher is faster.",
	"curve":           "Slows the pointer on small pushes, for exact aim. Higher is slower.",
	"nav_curve":       "Slows moves over the keys on small pushes. Higher is slower.",
	"deadzone":        "Sets how far a stick must move to count. Raise it if a stick drifts.",
	"long_press_ms":   "Sets how long to hold for accents or for Super alone.",
	"mode_hold_ms":    "Sets how long to hold for mouse mode, settings and leaving Pad Test.",
	"repeat_delay_ms": "Sets how long to hold a key before it repeats.",
	"repeat_rate_ms":  "Sets the time between repeats. Lower is faster.",
	"press":           "Types the highlighted key.",
	"close":           "Tap to close the keyboard. Hold for mouse mode.",
	"backspace":       "Deletes the last letter.",
	"space":           "Types a space.",
	"shift":           "Hold for capitals, symbols and accents.",
	"enter":           "Presses Enter.",
	"left_click":      "Clicks the left mouse button. Hold to drag.",
	"right_click":     "Clicks the right mouse button.",
	"position_toggle": "Moves the keyboard to the top or bottom of the screen.",
	"part":            "Picks which part of the keyboard to color. Press for the full list.",
	"pick_color":      "Opens a grid of colors. Adjust your pick with the rows below.",
	"hue":             "Sets the basic color, such as red, green or blue.",
	"saturation":      "Sets how strong the color is, from gray to full color.",
	"lightness":       "Sets how light the color is, from black to white.",
	"fix_contrast":    "Makes hard-to-see parts of your theme lighter or darker.",
	"reset_part":      "Puts this part back to the color of the theme you started from.",
	"delete_theme":    "Deletes this custom theme. Built-in themes stay.",
	"slot":            "Picks one of your five custom themes, or an empty slot for a new one.",
	"layout":          "Sets the letters on the keys. Use the same layout on your desktop.",
}

// helpLine is the line under the rows: what is wrong with the theme, else about the focused row
func (s *settingsState) helpLine() string {
	if s.page == pageColors {
		if warn := s.colors.warning(&s.cfg); warn != "" {
			return warn
		}
	}
	if len(s.pageRows()) == 0 {
		return ""
	}
	return rowHelp[s.focused().key]
}

// choiceTexts: words for config values, where the value itself is not one
var choiceTexts = map[string]map[string]string{
	"key_style": {"square": "Square", "rounded": "Rounded"},
	"layout":    {"us": "US", "gb": "UK", "de": "German", "fr": "French"},
	"position":  {"bottom": "Bottom", "top": "Top"},
	"key_hints": {"pad": "Pad Icons", "pad_color": "Pad Icons in Color", "generic": "Plain Icons",
		"text": "Text", "off": "Off"},
	"mouse": {"off": "Off", "right": "Right Stick", "left": "Left Stick"},
}

// sliderUnits: what a slider's number counts
var sliderUnits = map[string]string{
	"margin": "px", "padding": "px", "opacity": "%", "scale": "%", "deadzone": "%", "saturation": "%", "lightness": "%",
	"long_press_ms": "ms", "mode_hold_ms": "ms", "repeat_delay_ms": "ms", "repeat_rate_ms": "ms",
}

// valueText is the text a row shows for its value in c
func valueText(r settingsRow, c *Config) string {
	switch r.kind {
	case rowToggle:
		if r.get(c) != 0 {
			return "On"
		}
		return "Off"
	case rowSlider:
		if u := sliderUnits[r.key]; u != "" {
			return fmt.Sprintf("%d %s", r.get(c), u)
		}
		return strconv.Itoa(r.get(c))
	case rowAction:
		return r.text(c)
	case rowChoice:
	}
	i := r.get(c)
	if i < 0 {
		return "?"
	}
	return choiceText(r.key, r.page, r.choices(c)[i])
}

func choiceText(key string, page int, v string) string {
	if t, ok := choiceTexts[key][v]; ok {
		return t
	}
	switch {
	case key == "slot":
		return slotText(v)
	case v == "":
		return "Off"
	case key == "theme":
		if ct, ok := customThemes[v]; ok {
			return themeTitle(v) + " (from " + themeTitle(ct.base) + ")"
		}
		return themeTitle(v)
	case key == "part":
		return themeTitle(v)
	case key == "controller":
		if p, ok := ControllerProfiles[v]; ok {
			return p.Name
		}
		if v == ProfileAuto {
			return "Auto"
		}
	case key == "toggle_combo" || page == pageButtons:
		parts := strings.Split(v, "+")
		for i, b := range parts {
			parts[i] = buttonText(b)
		}
		return strings.Join(parts, " + ")
	}
	return v
}

// slotText is a custom theme slot with its state: "2 of 5", "3 of 5 (Empty)"
func slotText(v string) string {
	if v == "" {
		return "None"
	}
	t := v + " of " + strconv.Itoa(themeSlots)
	switch _, used := customThemes["custom_"+v]; {
	case used:
		return t
	case badThemeFiles["custom_"+v]:
		return t + " (Broken File)"
	}
	return t + " (Empty)"
}

// buttonText is a config button name as words: A, LB, Start, D-pad Up
func buttonText(name string) string {
	if d, ok := strings.CutPrefix(name, "dpad_"); ok {
		name = d
	}
	switch name {
	case "up", "down", "left", "right":
		return "D-pad " + capFirst(name)
	}
	if len(name) <= 2 {
		return strings.ToUpper(name)
	}
	return capFirst(name)
}

// titleCase capitalizes every word but the short joining ones after the first:
// "rose pine" -> "Rose Pine", "pad icons in color" -> "Pad Icons in Color"
func titleCase(s string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		if i > 0 && smallWords[w] {
			continue
		}
		// "(hold)" and "show/hide" cap each part
		parts := strings.Split(w, "/")
		for j, p := range parts {
			if rest, ok := strings.CutPrefix(p, "("); ok {
				parts[j] = "(" + capFirst(rest)
			} else {
				parts[j] = capFirst(p)
			}
		}
		words[i] = strings.Join(parts, "/")
	}
	return strings.Join(words, " ")
}

var smallWords = map[string]bool{"a": true, "and": true, "in": true, "of": true, "or": true, "the": true, "to": true}

// themeTitle is a theme's config name as shown: tokyo_night -> Tokyo Night
func themeTitle(name string) string {
	return titleCase(strings.ReplaceAll(name, "_", " "))
}

func capFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
