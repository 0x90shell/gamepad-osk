package main

import (
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

func germanLoop(t *testing.T) *testLoop {
	t.Helper()
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	l := newTestLoop(t)
	l.app.kb.Layout = layoutFor("de")
	return l
}

// Each label of the German keys is what that key types in the real German layout
func TestGermanLabels(t *testing.T) {
	xkbcli, err := exec.LookPath("xkbcli")
	if err != nil {
		t.Skip("no xkbcli")
	}
	dead := map[string]string{"^": "dead_circumflex", "´": "dead_acute", "`": "dead_grave"}
	row := regexp.MustCompile(`(?m)^(\d+) +\S+ +1 +German +(\d) `)
	altGr := 0
	for r, keys := range layoutFor("de")[1:5] {
		for _, key := range keys {
			if key.IsModifier || key.Label == "Tab" || key.Label == "Bksp" || key.Label == "Enter" {
				continue
			}
			for level, label := range []string{key.Label, key.ShiftLabel, key.AltGrLabel} {
				if label == "" && level == 2 {
					continue
				}
				if level == 2 {
					altGr++
				}
				args := []string{"how-to-type", "--layout", "de", label}
				if sym := dead[label]; sym != "" {
					args = []string{"how-to-type", "--layout", "de", "--keysym", sym}
				}
				out, err := exec.Command(xkbcli, args...).Output() //nolint:gosec,noctx // a test tool
				if err != nil {
					t.Skipf("xkbcli %v: %v", args, err) // before 1.0 it cannot
				}
				want := []string{strconv.Itoa(key.Code + 8), strconv.Itoa(level + 1)}
				if !slices.ContainsFunc(row.FindAllStringSubmatch(string(out), -1), func(m []string) bool { return slices.Equal(m[1:], want) }) {
					t.Errorf("row %d, %q: not key %s at level %s:\n%s", r+1, label, want[0], want[1], out)
				}
			}
		}
	}
	if altGr != 12 {
		t.Errorf("%d AltGr symbols, want 12", altGr)
	}
}

// The German keys are the US ones in the same rows of the same width, with the key left of Y added
func TestGermanKeys(t *testing.T) {
	us, de := layoutFor("us"), layoutFor("de")
	codes := func(row []KeyDef) (out []int, width float64) {
		for _, key := range row {
			out = append(out, key.Code)
			width += key.Width
		}
		slices.Sort(out)
		return out, width
	}
	for r := range us {
		want, w := codes(us[r])
		if r == 4 {
			want = append(want, KEY_102ND)
			slices.Sort(want)
		}
		if got, dw := codes(de[r]); !slices.Equal(got, want) || dw != w {
			t.Errorf("row %d: keys %v width %v, want %v width %v", r, got, dw, want, w)
		}
	}
	if len(de) != len(us) || layoutFor("")[2][1].AltGrLabel != "" {
		t.Error("the US keys are not the default")
	}
}

func TestAltGr(t *testing.T) {
	l := germanLoop(t)
	kb := l.app.kb
	altGrOn := func() {
		cursorOn(t, kb, "AltGr")
		kb.PressCurrent(l.app.inj)
		if !kb.AltGrActive {
			t.Fatal("AltGr is not armed")
		}
	}
	press := func(code uint16) []keyEvent {
		return []keyEvent{{KEY_RIGHTALT, 1}, {code, 1}, {code, 0}, {KEY_RIGHTALT, 0}}
	}
	for _, shift := range []bool{false, true} {
		altGrOn()
		kb.ShiftActive, kb.CapsActive, kb.KeyboardLock = shift, shift, shift // none of them changes the symbol
		cursorOn(t, kb, "q")
		if got := kb.DisplayLabel(kb.CurrentKey()); got != "@" {
			t.Errorf("q shows %q, want @", got)
		}
		l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
		if got := l.keys(); !slices.Equal(got, press(KEY_Q)) {
			t.Errorf("shift %v: sent %v", shift, got)
		}
		if l.app.repeatAction != ActionNone {
			t.Error("@ repeats, as q")
		}
		l.app.handleAction(Action{Type: ActionPress}, kb, l.app.inj, l.app.rend)
		if got := l.keys(); len(got) != 0 || kb.SkipPress {
			t.Errorf("letting go sent %v", got)
		}
		if kb.AltGrActive || kb.DisplayLabel(kb.CurrentKey()) == "@" {
			t.Error("AltGr is still on after a key")
		}
		kb.CapsActive, kb.KeyboardLock = false, false
	}
	l.app.handleAction(Action{Type: ActionPressStart}, kb, l.app.inj, l.app.rend)
	if l.app.repeatAction != ActionPressRepeat {
		t.Error("q does not repeat without AltGr")
	}
	l.app.stopRepeat()
	l.keys()

	// with Ctrl it is an Alt where the desktop is not German
	altGrOn()
	kb.CtrlActive = true
	cursorOn(t, kb, "Esc")
	kb.PressCurrent(l.app.inj)
	if got := l.keys(); len(got) != 0 {
		t.Errorf("Ctrl+AltGr+Esc sent %v", got)
	}

	altGrOn()
	if !isModActive(kb.CurrentKey(), kb) {
		t.Error("the AltGr key does not show it is on")
	}
	l.app.releaseHeld()
	if kb.AltGrActive {
		t.Error("AltGr stays on when the keyboard hides")
	}
}

// Caps changes ä, ö and ü, not ß
func TestGermanCaps(t *testing.T) {
	kb := NewKeyboardState(layoutFor("de"))
	kb.CapsActive = true
	for label, want := range map[string]string{"ä": "Ä", "ö": "Ö", "ü": "Ü", "ß": "ß", "z": "Z"} {
		cursorOn(t, kb, label)
		if got := kb.DisplayLabel(kb.CurrentKey()); got != want {
			t.Errorf("%s with Caps shows %q, want %q", label, got, want)
		}
		if mark := kb.CornerLabel(kb.CurrentKey()); (mark == "") != (label != "ß") {
			t.Errorf("%s: Shift mark %q", label, mark)
		}
	}
}

// With Caps Lock on, the desktop would turn ß and µ into other letters, so they go out as text
func TestGermanCapsLock(t *testing.T) {
	l := germanLoop(t)
	kb := l.app.kb
	var text []int
	l.app.inj.accents = []accentMethod{func(cp int) bool { text = append(text, cp); return true }}
	for _, lock := range []bool{false, true} {
		for _, c := range []struct {
			label       string
			altGr, ctrl bool
			code        uint16
			asText      int
		}{{"ß", false, false, KEY_MINUS, 0xdf}, {"m", true, false, KEY_M, 0xb5}, {"ß", false, true, KEY_MINUS, 0}, {"ß", true, false, KEY_MINUS, 0},
			{"m", false, false, KEY_M, 0}} {
			text = nil
			kb.KeyboardLock, kb.AltGrActive, kb.CtrlActive = lock, c.altGr, c.ctrl
			cursorOn(t, kb, c.label)
			kb.PressCurrent(l.app.inj)
			sent := slices.Contains(l.keys(), keyEvent{c.code, 1})
			if asText := lock && c.asText != 0; sent == asText || asText != slices.Equal(text, []int{c.asText}) {
				t.Errorf("lock %v, %+v: key sent %v, text %x", lock, c, sent, text)
			}
			if kb.AltGrActive || kb.CtrlActive {
				t.Errorf("%+v: a modifier is still on", c)
			}
		}
	}
}

// The places of the keys that differ from the US ones
func TestGermanPlaces(t *testing.T) {
	want := map[int]string{KEY_GRAVE: "^°", KEY_2: "2\"²", KEY_3: "3§³", KEY_6: "6&", KEY_7: "7/{", KEY_8: "8([", KEY_9: "9)]", KEY_0: "0=}",
		KEY_MINUS: "ß?\\", KEY_EQUAL: "´`", KEY_Q: "qQ@", KEY_E: "eE€", KEY_Y: "zZ", KEY_Z: "yY", KEY_LEFTBRACE: "üÜ", KEY_RIGHTBRACE: "+*~",
		KEY_BACKSLASH: "#'", KEY_SEMICOLON: "öÖ", KEY_APOSTROPHE: "äÄ", KEY_102ND: "<>|", KEY_M: "mMµ", KEY_COMMA: ",;", KEY_DOT: ".:", KEY_SLASH: "-_"}
	us := map[int]string{}
	for _, row := range layoutFor("us")[1:5] {
		for _, key := range row {
			us[key.Code] = key.Label + key.ShiftLabel
		}
	}
	for _, row := range layoutFor("de")[1:5] {
		for _, key := range row {
			w, ok := want[key.Code]
			if !ok {
				w = us[key.Code]
			}
			if got := key.Label + key.ShiftLabel + key.AltGrLabel; got != w {
				t.Errorf("key %d shows %q, want %q", key.Code, got, w)
			}
		}
	}
}

// Undo and Redo press the German places when the desktop does not say its layout, and still follow one that does
func TestGermanShortcuts(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	old := waylandKeymap
	defer func() { waylandKeymap = old }()
	for _, tc := range []struct {
		german     bool
		keymap     string
		undo, redo uint16
	}{
		{false, "", KEY_Z, KEY_Y},
		{true, "", KEY_Y, KEY_Z},
		{true, `<AB01> = 52; <AD06> = 29; key <AB01> { [ z, Z ] }; key <AD06> { [ y, Y ] };`, KEY_Z, KEY_Y},
	} {
		l := germanLoop(t)
		l.app.inj.german = newInjector(nil, KeysConfig{Layout: map[bool]string{true: "de", false: "us"}[tc.german]}).german
		waylandKeymap = func() string { return tc.keymap }
		for label, want := range map[string]uint16{"Undo": tc.undo, "Redo": tc.redo, "Cut": KEY_X} {
			cursorOn(t, l.app.kb, label)
			l.app.kb.PressCurrent(l.app.inj)
			if got := l.keys(); !slices.Contains(got, keyEvent{want, 1}) {
				t.Errorf("german %v, keymap %q, %s: sent %v, want %d", tc.german, tc.keymap, label, got, want)
			}
		}
	}
}
