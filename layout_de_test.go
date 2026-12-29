package main

import (
	"cmp"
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

// Each label is what that key types in the desktop's real layout
func TestLayoutLabels(t *testing.T) {
	xkbcli, err := exec.LookPath("xkbcli")
	if err != nil {
		t.Skip("no xkbcli")
	}
	if err := exec.Command(xkbcli, "how-to-type", "--layout", "us", "a").Run(); err != nil { //nolint:gosec,noctx // a test tool
		t.Skipf("xkbcli how-to-type: %v", err) // before 1.0 it cannot
	}
	// keys that wait for the next letter
	dead := map[string]map[string]string{
		"de": {"^": "dead_circumflex", "´": "dead_acute", "`": "dead_grave"},
		"fr": {"^0": "dead_circumflex", "¨": "dead_diaeresis"}, // AltGr and ç is a ^ that does not wait
	}
	row := regexp.MustCompile(`(?m)^(\d+) +\S+ +1 +(?:German|French|English \(UK\)) +(\d) `)
	for layout, wantAltGr := range map[string]int{"gb": 1, "de": 12, "fr": 13} {
		altGr := 0
		for r, keys := range layoutFor(layout)[1:5] {
			for _, key := range keys {
				if key.IsModifier || key.Label == "Tab" || key.Label == "Bksp" || key.Label == "Enter" {
					continue
				}
				for level, label := range []string{key.Label, key.ShiftLabel, key.AltGrLabel} {
					if label == "" && (level == 2 || key.Label == "²") { // what Shift and ² type differs between versions
						continue
					}
					if level == 2 {
						altGr++
					}
					args := []string{"how-to-type", "--layout", layout, label}
					if sym := cmp.Or(dead[layout][label], dead[layout][label+strconv.Itoa(level)]); sym != "" {
						args = []string{"how-to-type", "--layout", layout, "--keysym", sym}
					}
					out, err := exec.Command(xkbcli, args...).Output() //nolint:gosec,noctx // a test tool
					if err != nil {
						t.Errorf("xkbcli %v: %v", args, err)
						continue
					}
					want := []string{strconv.Itoa(key.Code + 8), strconv.Itoa(level + 1)}
					if !slices.ContainsFunc(row.FindAllStringSubmatch(string(out), -1), func(m []string) bool { return slices.Equal(m[1:], want) }) {
						t.Errorf("%s row %d, %q: not key %s at level %s:\n%s", layout, r+1, label, want[0], want[1], out)
					}
				}
			}
		}
		if altGr != wantAltGr {
			t.Errorf("%s: %d AltGr symbols, want %d", layout, altGr, wantAltGr)
		}
	}
}

// Each layout has the US keys in the same rows of the same width, with the key left of Y or Z added
func TestLayoutKeys(t *testing.T) {
	codes := func(row []KeyDef) (out []int, width float64) {
		for _, key := range row {
			out = append(out, key.Code)
			width += key.Width
		}
		slices.Sort(out)
		return out, width
	}
	us := layoutFor("us")
	for _, name := range layoutNames[1:] {
		other := layoutFor(name)
		if len(other) != len(us) || other[2][1].Code != KEY_Q || other[4][1].Code != KEY_102ND {
			t.Fatalf("%s: not its own layout", name)
		}
		for r := range us {
			want, w := codes(us[r])
			if r == 4 {
				want = append(want, KEY_102ND)
				slices.Sort(want)
			}
			if got, ow := codes(other[r]); !slices.Equal(got, want) || ow != w {
				t.Errorf("%s row %d: keys %v width %v, want %v width %v", name, r, got, ow, want, w)
			}
		}
	}
	if code, _ := keyOf(layoutFor(""), 'z'); code != KEY_Z {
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

// Undo and the others press the layout's places when the desktop does not say its own, and still follow one that does
func TestLayoutShortcuts(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	old := waylandKeymap
	defer func() { waylandKeymap = old }()
	usKeymap := `<AB01> = 52; <AD06> = 29; key <AB01> { [ z, Z ] }; key <AD06> { [ y, Y ] };`
	for _, tc := range []struct {
		layout, keymap  string
		undo, redo, all uint16
	}{
		{"us", "", KEY_Z, KEY_Y, KEY_A},
		{"gb", "", KEY_Z, KEY_Y, KEY_A},
		{"de", "", KEY_Y, KEY_Z, KEY_A},
		{"fr", "", KEY_W, KEY_Y, KEY_Q},
		{"de", usKeymap, KEY_Z, KEY_Y, KEY_A},
	} {
		l := germanLoop(t)
		fd := l.app.inj.fd
		l.app.inj = newInjector(fd, KeysConfig{Layout: tc.layout})
		waylandKeymap = func() string { return tc.keymap }
		for label, want := range map[string]uint16{"Undo": tc.undo, "Redo": tc.redo, "SelAll": tc.all, "Cut": KEY_X} {
			cursorOn(t, l.app.kb, label)
			l.app.kb.PressCurrent(l.app.inj)
			if got := l.keys(); !slices.Contains(got, keyEvent{want, 1}) {
				t.Errorf("%s, keymap %q, %s: sent %v, want %d", tc.layout, tc.keymap, label, got, want)
			}
		}
	}
}

// Accent codes are hex digits. On the French keys the digits need Shift, held until after Enter: apps take its release
// for the end of the code.
func TestLayoutAccentCodes(t *testing.T) {
	tap := func(codes ...uint16) (out []keyEvent) {
		for _, c := range codes {
			out = append(out, keyEvent{c, 1}, keyEvent{c, 0})
		}
		return out
	}
	start := []keyEvent{{KEY_LEFTCTRL, 1}, {KEY_LEFTSHIFT, 1}, {KEY_U, 1}, {KEY_U, 0}, {KEY_LEFTSHIFT, 0}, {KEY_LEFTCTRL, 0}}
	for _, tc := range []struct {
		layout string
		char   int
		want   []keyEvent
	}{
		{"us", 0xea, tap(KEY_0, KEY_0, KEY_E, KEY_A, KEY_ENTER)},
		{"gb", 0xea, tap(KEY_0, KEY_0, KEY_E, KEY_A, KEY_ENTER)},
		{"de", 0xea, tap(KEY_0, KEY_0, KEY_E, KEY_A, KEY_ENTER)},
		{"fr", 0xea, slices.Concat([]keyEvent{{KEY_LEFTSHIFT, 1}}, tap(KEY_0, KEY_0, KEY_E, KEY_Q, KEY_ENTER), []keyEvent{{KEY_LEFTSHIFT, 0}})},
		{"fr", 0x153, slices.Concat([]keyEvent{{KEY_LEFTSHIFT, 1}}, tap(KEY_0, KEY_1, KEY_5, KEY_3, KEY_ENTER), []keyEvent{{KEY_LEFTSHIFT, 0}})},
	} {
		l := germanLoop(t)
		l.app.inj.layout = tc.layout
		l.app.inj.typeCode(tc.char)
		if got := l.keys(); !slices.Equal(got, slices.Concat(start, tc.want)) {
			t.Errorf("%s: %c sent as %v, want %v", tc.layout, tc.char, got, tc.want)
		}
	}
}

// With Caps Lock on, the desktop makes the French é a capital: it goes out as text. With Shift it is a digit.
func TestFrenchCapsLock(t *testing.T) {
	l := germanLoop(t)
	kb := l.app.kb
	kb.Layout = layoutFor("fr")
	var text []int
	l.app.inj.accents = []accentMethod{func(cp int) bool { text = append(text, cp); return true }}
	kb.KeyboardLock = true
	cursorOn(t, kb, "é")
	kb.PressCurrent(l.app.inj)
	if got := l.keys(); len(got) != 0 || !slices.Equal(text, []int{0xe9}) {
		t.Errorf("é: sent %v, text %x", got, text)
	}
	kb.ShiftActive = true
	kb.PressCurrent(l.app.inj)
	if got := chords(l.keys()); !slices.Equal(got, []string{"Shift+3"}) || len(text) != 1 {
		t.Errorf("Shift and é: sent %v, text %x", got, text)
	}
	l.app.inj.accents = nil // no way to type text: the key alone, no code
	cursorOn(t, kb, "é")
	kb.PressCurrent(l.app.inj)
	if got := chords(l.keys()); !slices.Equal(got, []string{"3"}) {
		t.Errorf("é without a text method: sent %v", got)
	}
	cursorOn(t, kb, "a") // a letter key: Shift flipped, as on US
	kb.PressCurrent(l.app.inj)
	if got := chords(l.keys()); !slices.Equal(got, []string{"Shift+16"}) {
		t.Errorf("a: sent %v", got)
	}
}
