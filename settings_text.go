package main

// Settings window texts: a label per row and a text per value. English only for now.

import (
	"fmt"
	"strconv"
	"strings"
)

var pageLabels = []string{pageLook: "Look", pagePad: "Pad and typing", pageButtons: "Buttons"}

var rowLabels = map[string]string{
	"theme":            "Theme",
	"key_style":        "Key shape",
	"key_shadow":       "Key shadow",
	"opacity":          "Opacity",
	"position":         "Position",
	"scale":            "Width",
	"key_hints":        "Button hints",
	"legend":           "Legend",
	"follow_caps_lock": "Follow Caps Lock",
	"controller":       "Controller",
	"toggle_combo":     "Show/hide combo",
	"mouse":            "Mouse",
	"sensitivity":      "Mouse speed",
	"curve":            "Mouse curve",
	"nav_curve":        "Stick curve",
	"deadzone":         "Stick dead zone",
	"long_press_ms":    "Long press",
	"repeat_delay_ms":  "Repeat delay",
	"repeat_rate_ms":   "Repeat rate",
	"press":            "Type",
	"close":            "Close",
	"backspace":        "Backspace",
	"space":            "Space",
	"shift":            "Shift",
	"enter":            "Enter",
	"left_click":       "Left click",
	"right_click":      "Right click",
	"position_toggle":  textFlip,
}

// choiceTexts: words for config values, where the value itself is not one
var choiceTexts = map[string]map[string]string{
	"key_style": {"square": "Square", "rounded": "Rounded"},
	"position":  {"bottom": "Bottom", "top": "Top"},
	"key_hints": {"pad": "Pad icons", "pad_color": "Pad icons in color", "generic": "Plain icons",
		"text": "Text", "off": "Off"},
	"mouse": {"off": "Off", "right": "Right stick", "left": "Left stick"},
}

// sliderUnits: what a slider's number counts
var sliderUnits = map[string]string{
	"opacity": "%", "scale": "%", "deadzone": "%",
	"long_press_ms": "ms", "repeat_delay_ms": "ms", "repeat_rate_ms": "ms",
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
	case v == "":
		return "Off"
	case key == "theme":
		return capFirst(strings.ReplaceAll(v, "_", " "))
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

// buttonText is a config button name as words: A, LB, Start, D-pad up
func buttonText(name string) string {
	if d, ok := strings.CutPrefix(name, "dpad_"); ok {
		name = d
	}
	switch name {
	case "up", "down", "left", "right":
		return "D-pad " + name
	}
	if len(name) <= 2 {
		return strings.ToUpper(name)
	}
	return capFirst(name)
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
