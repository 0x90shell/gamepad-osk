package main

import "testing"

// Every row changes the preview's key exactly when it changes the picture.
// A row that does not change the config at all (a refused step) is a test bug.
func TestPreviewKeyRows(t *testing.T) {
	noPicture := map[string]bool{
		"opacity":  true, // drawn as the picture's alpha, not in it
		"position": true, "follow_caps_lock": true, "sensitivity": true, "curve": true,
		"nav_curve": true, "deadzone": true, "long_press_ms": true, "mode_hold_ms": true, "repeat_delay_ms": true,
		"repeat_rate_ms": true,
	}
	orig := DefaultConfig()
	rows := map[string]bool{}
	for _, r := range settingsRows(orig) {
		rows[r.key] = true
	}
	for k := range noPicture {
		if !rows[k] {
			t.Errorf("%s is not a row", k)
		}
	}
	for _, r := range settingsRows(orig) {
		for _, dir := range []int{1, -1} {
			cfg := orig
			changeRow(r, &cfg, dir)
			if cfg == orig {
				continue // at an end: the other direction moves
			}
			changed := pictureConfig(cfg) != pictureConfig(orig)
			if changed == noPicture[r.key] {
				t.Errorf("%s (dir %d): picture key changed %v, want %v", r.key, dir, changed, !noPicture[r.key])
			}
			goto next
		}
		t.Errorf("%s: neither direction changed the config", r.key)
	next:
	}
}

// A fixed key size ignores scale, so scale is not in the picture then
func TestPictureConfigUnitSize(t *testing.T) {
	a, b := DefaultConfig(), DefaultConfig()
	b.Keys.Scale += 10
	if pictureConfig(a) == pictureConfig(b) {
		t.Error("scale changed with auto size: same picture key")
	}
	a.Keys.UnitSize, b.Keys.UnitSize = 50, 50
	if pictureConfig(a) != pictureConfig(b) {
		t.Error("scale changed with unit_size 50: picture key changed")
	}
}

// The edited config as the keyboard would resolve it on the window's pad
func TestPreviewGamepad(t *testing.T) {
	pad := previewPad{detected: ProfilePlayStation, autoSwapXY: true, autoSwapAB: true}
	cfg := DefaultConfig()
	cfg.Gamepad.Controller, cfg.Gamepad.SwapXY, cfg.Gamepad.SwapAB = ProfileAuto, "auto", "auto"
	got, p := previewGamepad(cfg, pad)
	if p.Name != ControllerProfiles[ProfilePlayStation].Name || got.Gamepad.SwapXY != "true" || got.Gamepad.SwapAB != "true" {
		t.Errorf("auto: profile %q swap_xy %q swap_ab %q, want the pad's picks", p.Name, got.Gamepad.SwapXY, got.Gamepad.SwapAB)
	}
	cfg.Gamepad.Controller, cfg.Gamepad.SwapXY, cfg.Gamepad.SwapAB = ProfileXbox, "false", "false"
	got, p = previewGamepad(cfg, pad)
	if p.Name != ControllerProfiles[ProfileXbox].Name || got.Gamepad.SwapXY != "false" || got.Gamepad.SwapAB != "false" {
		t.Errorf("set: profile %q swap_xy %q swap_ab %q, want the config's", p.Name, got.Gamepad.SwapXY, got.Gamepad.SwapAB)
	}
	cfg.Gamepad.Controller, cfg.Gamepad.SwapXY = ProfileAuto, "auto"
	got, p = previewGamepad(cfg, previewPad{})
	if p.Name != ControllerProfiles[ProfileGeneric].Name || got.Gamepad.SwapXY != "auto" {
		t.Errorf("no pad: profile %q swap_xy %q, want generic, auto", p.Name, got.Gamepad.SwapXY)
	}
}

func TestFitPreview(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int32
		box  irect
		want irect
	}{
		{"wide picture", 1000, 250, irect{10, 20, 500, 200}, irect{10, 57, 500, 125}},
		{"tall box", 400, 400, irect{0, 0, 600, 200}, irect{200, 0, 200, 200}},
		{"never larger", 300, 100, irect{0, 0, 900, 600}, irect{300, 250, 300, 100}},
		{"empty box", 300, 100, irect{5, 5, 0, 0}, irect{5, 5, 0, 0}},
	} {
		got := fitPreview(tc.w, tc.h, tc.box)
		if got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		if got.W > 0 && !tc.box.contains(got) {
			t.Errorf("%s: %v outside the box %v", tc.name, got, tc.box)
		}
	}
	// the three window sizes the layout tests use
	for _, s := range [][2]int32{{1280, 720}, {1920, 1080}, {3840, 2160}} {
		u, w, h := settingsSize(s[0], s[1])
		l := layoutSettings(w, h, u, len(pageLabels))
		got := fitPreview(1300, 330, l.preview)
		if got.W <= 0 || !l.preview.contains(got) {
			t.Errorf("%dx%d: %v not inside the preview box %v", s[0], s[1], got, l.preview)
		}
	}
}

func TestHalvings(t *testing.T) {
	for _, tc := range []struct {
		w, want int32
		n       int
	}{
		{1300, 700, 0}, {1300, 650, 0}, {1300, 649, 1}, {1300, 300, 2}, {3800, 500, 2}, {1300, 0, 0},
	} {
		if got := halvings(tc.w, tc.want); got != tc.n {
			t.Errorf("halvings(%d, %d) = %d, want %d", tc.w, tc.want, got, tc.n)
		}
	}
}

func TestCheckerOn(t *testing.T) {
	if checkerOn(1) || !checkerOn(0.99) || !checkerOn(0.5) {
		t.Error("the checker shows only when opacity is under 1")
	}
}

// Fields no row edits still change the picture, so they stay in the key
func TestPictureConfigKeeps(t *testing.T) {
	for name, edit := range map[string]func(c *Config){
		"padding":     func(c *Config) { c.Keys.Padding++ },
		"unit_size":   func(c *Config) { c.Keys.UnitSize = 40 },
		"shift label": func(c *Config) { c.Gamepad.Buttons.Shift = "rb" },
		"mouse":       func(c *Config) { c.Mouse.Enabled = !c.Mouse.Enabled },
	} {
		a, b := DefaultConfig(), DefaultConfig()
		edit(&b)
		if a == b {
			t.Fatalf("%s: the edit changed nothing", name)
		}
		if pictureConfig(a) == pictureConfig(b) {
			t.Errorf("%s: not in the picture key", name)
		}
	}
}

// With no pad open the preview assumes both sticks, as the keyboard does
// (the Caps badge and the stick legend items need them)
func TestPreviewPadNoPad(t *testing.T) {
	gp := NewGamepadReader(DefaultConfig())
	if got := gp.previewPad(); got != (previewPad{sticks: bothSticks}) {
		t.Errorf("no pad: %+v, want both sticks and nothing detected", got)
	}
}

// The keyboard and the preview size from one function: the bar height and
// window size are those the keyboard used before they were shared
func TestKeyboardSize(t *testing.T) {
	for _, h := range [][2]int32{{30, 20}, {50, 20}, {59, 23}, {100, 40}} {
		if got := statusHeight(h[0]); got != h[1] {
			t.Errorf("statusHeight(%d) = %d, want %d", h[0], got, h[1])
		}
	}
	for _, monW := range []int32{1280, 1920, 3840} {
		for _, scale := range []int{30, 70, 100} {
			cfg := DefaultConfig()
			cfg.Keys.Scale = scale
			unit, pad, w, h := keyboardSize(LayoutQWERTY, monW, cfg)
			wantUnit := CalcUnitSize(LayoutQWERTY, monW, cfg)
			wantPad := int32(cfg.Keys.Padding) //nolint:gosec // G115: the default padding
			ww, wh := CalcWindowSize(LayoutQWERTY, wantUnit, wantPad, max32(20, int32(float64(wantUnit)*0.4)))
			if unit != wantUnit || pad != wantPad || w != ww || h != wh {
				t.Errorf("%d px, scale %d: %d %d %dx%d, want %d %d %dx%d", monW, scale, unit, pad, w, h, wantUnit, cfg.Keys.Padding, ww, wh)
			}
		}
	}
}
