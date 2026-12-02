package main

import (
	"reflect"
	"strings"
	"testing"
)

// key_hints = generic is the glyphs as before; off leaves only the Theme
// key's gear, which names no button.
func TestKeyHintsOffLeavesOnlyTheGear(t *testing.T) {
	g := DefaultConfig().Gamepad
	glyph := BuildKeyHints(g, "generic")
	if want := BuildKeyGlyphs(g); !reflect.DeepEqual(glyph, want) {
		t.Errorf("generic: %+v, want the glyphs %+v", glyph, want)
	}
	for _, k := range []int{KEY_BACKSPACE, KEY_SPACE, KEY_ENTER, KEY_LEFTSHIFT, KEY_RIGHTSHIFT, KEY_CAPSLOCK} {
		if glyph[k].Glyph == "" {
			t.Errorf("generic: key %d has no hint", k)
		}
	}
	off := BuildKeyHints(g, "off")
	if len(off) != 1 || off[0] != glyph[0] || off[0].Glyph != "⚙" {
		t.Errorf("off: %+v, want only the gear", off)
	}
}

func TestKeyHintsSetting(t *testing.T) {
	if got := DefaultConfig().Theme.KeyHints; got != "pad" {
		t.Fatalf("default key_hints = %q, want pad", got)
	}
	cfg := DefaultConfig()
	if err := parseINI(strings.NewReader("[theme]\nkey_hints = off\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := writeINI(&b, cfg); err != nil {
		t.Fatal(err)
	}
	back := DefaultConfig()
	if err := parseINI(strings.NewReader(b.String()), &back); err != nil {
		t.Fatal(err)
	}
	if back.Theme.KeyHints != "off" {
		t.Errorf("round trip: key_hints = %q, want off", back.Theme.KeyHints)
	}
}
