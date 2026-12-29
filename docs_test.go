package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func readDoc(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: files of this repo
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func guides(t *testing.T) []string {
	t.Helper()
	docs, err := filepath.Glob("docs/*.md")
	if err != nil || len(docs) == 0 {
		t.Fatalf("docs: %v, %v", docs, err)
	}
	return append(docs, "README.md")
}

var (
	docSection = regexp.MustCompile(`^\[([a-z.]+)\]`)
	docKey     = regexp.MustCompile(`^([a-z_]+) =`)
	docRange   = regexp.MustCompile(`#.*?([0-9.]+)-([0-9.]+)`)
)

// exampleKeys maps each key in config.example to its section
func exampleKeys(t *testing.T) map[string]string {
	t.Helper()
	keys, section := map[string]string{}, ""
	for l := range strings.Lines(readDoc(t, "config.example")) {
		if m := docSection.FindStringSubmatch(l); m != nil {
			section = m[1]
		} else if m := docKey.FindStringSubmatch(l); m != nil {
			keys[m[1]] = section
		}
	}
	return keys
}

// iniProblems is what the app warns about in a piece of config
func iniProblems(t *testing.T, text string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return append(checkConfigFile(path), checkConfig(parseINIBytes([]byte(text)))...)
}

// The ranges in config.example's comments are the ones the app enforces
func TestExampleRanges(t *testing.T) {
	keys, n := exampleKeys(t), 0
	for l := range strings.Lines(readDoc(t, "config.example")) {
		key, r := docKey.FindStringSubmatch(l), docRange.FindStringSubmatch(l)
		if key == nil || r == nil {
			continue
		}
		n++
		step, prec := 1.0, 0
		if strings.Contains(r[1]+r[2], ".") {
			step, prec = 0.01, 2
		}
		lo, _ := strconv.ParseFloat(r[1], 64)
		hi, _ := strconv.ParseFloat(r[2], 64)
		for v, ok := range map[float64]bool{lo - step: false, lo: true, hi: true, hi + step: false} {
			text := fmt.Sprintf("[%s]\n%s = %.*f\n", keys[key[1]], key[1], prec, v)
			if got := iniProblems(t, text); (len(got) == 0) != ok {
				t.Errorf("%s: comment says %s-%s, %.*f gives %q", key[1], r[1], r[2], prec, v, got)
			}
		}
	}
	if n < 14 {
		t.Errorf("%d ranges found, want 14 or more", n)
	}
}

// Config shown in the guides and the man page is accepted by the app
func TestDocsConfig(t *testing.T) {
	keys, n := exampleKeys(t), 0
	try := func(file, text string) {
		n++
		if got := iniProblems(t, text); len(got) != 0 {
			t.Errorf("%s: %q gives %q", file, text, got)
		}
	}
	for _, file := range guides(t) {
		text := readDoc(t, file)
		for _, m := range regexp.MustCompile("(?s)```ini\n(\\[.*?)```").FindAllStringSubmatch(text, -1) {
			try(file, m[1])
		}
		for _, m := range regexp.MustCompile("`([a-z_]+) = ([^`]+)`").FindAllStringSubmatch(text, -1) {
			if keys[m[1]] == "" {
				t.Errorf("%s: %s is not a config key", file, m[1])
				continue
			}
			try(file, fmt.Sprintf("[%s]\n%s = %s\n", keys[m[1]], m[1], m[2]))
		}
	}
	m := regexp.MustCompile(`(?s)\.nf\n(\[.*?)\.fi`).FindStringSubmatch(readDoc(t, "gamepad-osk.1"))
	if m == nil {
		t.Fatal("no config in the man page")
	}
	try("gamepad-osk.1", m[1])
	if n < 10 {
		t.Errorf("%d pieces of config found, want 10 or more", n)
	}
}

// docs/configuration.md names every key that the settings window lacks
func TestDocsKeysNotInWindow(t *testing.T) {
	m := regexp.MustCompile("Not in the window, so edit the file: (.*), and any").FindStringSubmatch(readDoc(t, "docs/configuration.md"))
	if m == nil {
		t.Fatal(`no "Not in the window" line`)
	}
	got := strings.Split(strings.ReplaceAll(m[1], "`", ""), ", ")
	row := map[string]string{"name": "theme", "enabled": "mouse", "mouse_stick": "mouse"}
	var want []string
	for key := range exampleKeys(t) {
		if rowLabels[key] == "" && rowLabels[row[key]] == "" {
			want = append(want, key)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("listed %v, not in the window %v", got, want)
	}
}

// The default buttons in the guide, the README and the man page are DefaultConfig's
func TestDocsDefaultButtons(t *testing.T) {
	b := DefaultConfig().Gamepad.Buttons
	name := func(s string) string { return strings.TrimSuffix(buttonLabel(s), " (hold)") }
	press, closeB, bksp, space := name(b.Press), name(b.Close), name(b.Backspace), name(b.Space)
	shift, enter, left, right := name(b.Shift), name(b.Enter), name(b.LeftClick), name(b.RightClick)
	flip := name(b.PositionToggle)
	for file, lines := range map[string][]string{
		"docs/controls.md": {
			"| " + press + " | Press the key", "| " + closeB + " | Tap: close", "| " + bksp + " | Backspace",
			"| " + space + " | Space", "| " + enter + " | Enter", "| " + shift + " (hold) | Shift",
			"| " + left + " or R3 (mouse stick click) | Left click", "| " + right + " | Right click",
			"| " + flip + " | Move the keyboard",
			// mouse mode: A, X and Y are its fixed places
			"| A, " + left + " or mouse stick click | Left click", "| X or " + right + " | Right click", "| Y | Back",
			"| " + shift + " + Y | Forward", "| Nav stick click | Middle click", "| " + shift + " + up/down | Mouse speed",
		},
		"README.md": {
			"| " + press + " | Press it", "| " + closeB + " | Tap: close",
			"| " + bksp + " / " + space + " / " + enter + " | Backspace / Space / Enter",
			"| " + shift + " (hold) | Shift", "| Right stick, " + left + ", " + right + " | Mouse, left click, right click",
			"| " + flip + " | Move the keyboard",
		},
		"gamepad-osk.1": {
			".B " + press + "\nPress the key.", ".B " + closeB + "\nTap: close.",
			".B " + bksp + ", " + space + ", " + enter + "\nBackspace, Space, Enter.", ".B " + shift + "\nHold for Shift.",
			".B " + left + ", " + right + "\nLeft and right mouse click.", ".B " + flip + "\nMove the keyboard",
		},
	} {
		text := readDoc(t, file)
		for _, l := range lines {
			if !strings.Contains(text, "\n"+l) {
				t.Errorf("%s: no line %q", file, l)
			}
		}
	}
}

// Links between the guides, the README and the other files lead somewhere
func TestDocsLinks(t *testing.T) {
	anchors := func(path string) []string {
		var out []string
		for _, m := range regexp.MustCompile(`(?m)^#+ (.*)$`).FindAllStringSubmatch(readDoc(t, path), -1) {
			s := regexp.MustCompile(`[^a-z0-9 _-]`).ReplaceAllString(strings.ToLower(m[1]), "")
			out = append(out, strings.ReplaceAll(s, " ", "-"))
		}
		return out
	}
	n := 0
	for _, file := range guides(t) {
		for _, m := range regexp.MustCompile(`\]\(([^)\s]+)\)`).FindAllStringSubmatch(readDoc(t, file), -1) {
			if strings.Contains(m[1], "://") {
				continue
			}
			n++
			path, anchor, _ := strings.Cut(m[1], "#")
			target := file
			if path != "" {
				target = filepath.Join(filepath.Dir(file), path)
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s: dead link %s", file, m[1])
			} else if anchor != "" && !slices.Contains(anchors(target), anchor) {
				t.Errorf("%s: no heading for %s", file, m[1])
			}
		}
	}
	if n < 100 {
		t.Errorf("%d links found, want 100 or more", n)
	}
}

// The sample theme file loads, and the guide lists the parts a theme file can set
func TestDocsThemeFile(t *testing.T) {
	text := readDoc(t, "docs/themes.md")
	sample := regexp.MustCompile("(?s)```ini\n(base = .*?)```").FindStringSubmatch(text)
	parts := regexp.MustCompile(`(?m)^The parts are (.*?)\.`).FindStringSubmatch(text)
	if sample == nil || parts == nil {
		t.Fatal("no sample theme file or list of parts")
	}
	if ct, notes, err := parseTheme(sample[1]); err != nil || len(notes) != 0 || len(ct.parts) == 0 {
		t.Errorf("sample gives %+v, %q, %v", ct, notes, err)
	}
	var got, want []string
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(parts[1], -1) {
		got = append(got, m[1])
	}
	for _, p := range themeParts {
		want = append(want, p.key)
	}
	if !slices.Equal(got, want) {
		t.Errorf("parts listed %v, want %v", got, want)
	}
}
