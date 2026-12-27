package main

// The settings window's preview: the keyboard as the edited config would
// draw it, rendered once per change at its real size and shown scaled down
// in the preview box. Opacity is shown over a checker when it is drawn.

import "math"

// previewPad is what the window's pad tells the preview: what auto would pick.
// Its zero value is not "no pad": with none the keyboard assumes both sticks.
type previewPad struct {
	detected               string // the profile auto picks; "" = no pad
	autoSwapXY, autoSwapAB bool
	sticks                 padSticks
}

// previewKey is everything that changes the preview's picture
type previewKey struct {
	cfg        Config
	theme      Theme  // cfg's, with the edits
	part       string // the theme part shown in use, see editedPart
	pad        previewPad
	monW       int32
	daemon     bool
	boxW, boxH int32
}

// pictureConfig keeps what changes the keyboard's picture. New fields are
// kept by default; this zeroes the ones known to change nothing on screen.
// Opacity is applied when the picture is drawn, not in it.
func pictureConfig(c Config) Config {
	c.Window.Opacity = 0
	c.Window.Position = ""
	c.Window.Margin = 0
	c.Keys.FollowCapsLock = false
	c.Keys.RepeatDelayMs, c.Keys.RepeatRateMs = 0, 0
	c.Gamepad.LongPressMs, c.Gamepad.ModeHoldMs = 0, 0
	c.Gamepad.Deadzone = 0
	c.Gamepad.NavCurve = 0
	c.Mouse.Sensitivity, c.Mouse.Curve = 0, 0
	if c.Keys.UnitSize > 0 {
		c.Keys.Scale = 0 // a fixed key size ignores the scale
	}
	return c
}

// previewGamepad is the edited config as the keyboard would resolve it on
// this pad: auto swaps and an auto profile take what the pad reports
func previewGamepad(c Config, p previewPad) (Config, ControllerProfile) {
	if (c.Gamepad.SwapXY == "auto" || c.Gamepad.SwapXY == "") && p.autoSwapXY {
		c.Gamepad.SwapXY = "true"
	}
	if (c.Gamepad.SwapAB == "auto" || c.Gamepad.SwapAB == "") && p.autoSwapAB {
		c.Gamepad.SwapAB = "true"
	}
	id := c.Gamepad.Controller
	if id == "" || id == ProfileAuto {
		id = p.detected
	}
	return c, GetControllerProfile(id)
}

// fitPreview places a w x h picture in box: aspect kept, never larger than
// its real size, centered
func fitPreview(w, h int32, box irect) irect {
	if w <= 0 || h <= 0 || box.W <= 0 || box.H <= 0 {
		return irect{box.X, box.Y, 0, 0}
	}
	s := min(1, float64(box.W)/float64(w), float64(box.H)/float64(h))
	fw, fh := int32(math.Round(float64(w)*s)), int32(math.Round(float64(h)*s))
	return irect{box.X + (box.W-fw)/2, box.Y + (box.H-fh)/2, fw, fh}
}

// halvings is how many times to halve a w-wide picture before one linear
// scale down to want: linear filtering reads 2x2 texels, so a smaller step
// than half skips pixels and text breaks up
func halvings(w, want int32) int {
	n := 0
	for want > 0 && w > 2*want {
		w /= 2
		n++
	}
	return n
}

// checkerOn is whether the preview shows its see-through checker
func checkerOn(opacity float64) bool { return opacity < 1 }

type preview struct {
	sdl    *SDLRenderer
	rend   *Renderer // one for the window's life; its fonts follow the key size
	full   *Texture  // the keyboard at its real size
	small  *Texture  // halved down to under twice the box, or full
	w, h   int32
	sw, sh int32 // small's size
	key    previewKey
	built  bool
	dump   string // test setting: write each picture here as a PNG
}

// update rebuilds the picture when its key changed; false if it failed
func (p *preview) update(k previewKey) bool {
	if p.built && k == p.key {
		return p.full != nil
	}
	p.key, p.built = k, true
	fail := func() bool {
		p.built = false // try again next frame, and never show the last config's picture
		p.destroyTextures()
		SDL3SetRenderTarget(p.sdl, nil)
		return false
	}
	cfg, prof := previewGamepad(k.cfg, k.pad)
	unit, pad, w, h := keyboardSize(layoutFor(cfg.Keys.Layout), k.monW, cfg)
	if p.rend == nil || p.rend.unit != unit {
		f, err := openFonts(unit)
		if err != nil {
			Debugf("Preview: fonts: %v", err)
			p.release()
			p.built = false
			return false
		}
		if p.rend == nil {
			p.rend = NewRenderer(p.sdl, k.theme, unit, pad, f)
		} else {
			p.rend.flushTexCache() // text is cached by font pointer: a new font may reuse an old address
			p.rend.closeFonts()
			p.rend.fonts = f
		}
	}
	r := p.rend
	rows, legendH := r.fitLegend(cfg, k.daemon, w, unit, pad)
	h += legendH
	r.unit, r.pad, r.statusH, r.legendRows = unit, pad, statusHeight(unit), rows
	r.theme = k.theme
	r.keyShadow = cfg.Theme.KeyShadow
	r.roundKeys = cfg.Theme.KeyStyle == "rounded"
	r.layerOpacity = 0 // no see-through layer: opacity is shown when drawn
	r.setTextColors()
	r.flushTexCache() // and the shape and clock caches: they would grow with every theme

	kb := NewKeyboardState(layoutFor(cfg.Keys.Layout))
	padMarks(kb, cfg, prof, k.pad.sticks, k.daemon)
	switch k.part {
	case "shift_on":
		kb.ShiftActive = true
	case "blink":
		kb.FlashKey(KEY_LEFTSHIFT)
	}

	if p.full == nil || p.w != w || p.h != h {
		p.destroyTextures()
		p.full = SDL3CreateTargetTexture(p.sdl, w, h)
		p.w, p.h = w, h
	}
	if p.full == nil || !SDL3SetRenderTarget(p.sdl, p.full) {
		Debugf("Preview: no %dx%d target", w, h)
		return fail()
	}
	r.drawFrame(kb)
	if p.dump != "" {
		dumpTarget(p.sdl, p.dump)
	}
	p.shrink(fitPreview(w, h, irect{0, 0, k.boxW, k.boxH}).W)
	SDL3SetRenderTarget(p.sdl, nil)
	Debugf("Preview: %dx%d unit=%d legend=%d pad=%q", w, h, unit, rows, k.pad.detected)
	return true
}

// shrink halves full until under twice want wide. Each step is a linear
// scale (SDL3's default for textures, SDL_render.h)
func (p *preview) shrink(want int32) {
	if p.small != nil && p.small != p.full {
		SDL3DestroyTexture(p.small)
	}
	p.small, p.sw, p.sh = p.full, p.w, p.h
	for range halvings(p.w, want) {
		nw, nh := max(1, p.sw/2), max(1, p.sh/2)
		t := SDL3CreateTargetTexture(p.sdl, nw, nh)
		if t == nil || !SDL3SetRenderTarget(p.sdl, t) {
			SDL3DestroyTexture(t)
			break
		}
		setColor(p.sdl, Color{})
		SDL3RenderClear(p.sdl)
		SDL3RenderTexture(p.sdl, p.small, nil, &FRect{W: float32(nw), H: float32(nh)})
		if p.small != p.full {
			SDL3DestroyTexture(p.small)
		}
		p.small, p.sw, p.sh = t, nw, nh
	}
}

// draw shows the picture in box at opacity, over a checker when see-through
func (p *preview) draw(box irect, opacity float64, u int32, border Color) {
	dst := fitPreview(p.w, p.h, box)
	if p.small == nil || dst.W <= 0 || dst.H <= 0 {
		return
	}
	if checkerOn(opacity) {
		cell := max(4, u/4)
		dark, light := Color{0x5a, 0x5a, 0x5a, 0xff}, Color{0x8c, 0x8c, 0x8c, 0xff}
		for y := dst.Y; y < dst.Y+dst.H; y += cell {
			for x := dst.X; x < dst.X+dst.W; x += cell {
				c := dark
				if ((x-dst.X)/cell+(y-dst.Y)/cell)%2 == 1 {
					c = light
				}
				setColor(p.sdl, c)
				SDL3RenderFillRect(p.sdl, FRect{X: float32(x), Y: float32(y),
					W: float32(min(cell, dst.X+dst.W-x)), H: float32(min(cell, dst.Y+dst.H-y))})
			}
		}
	}
	SDL3SetTextureAlphaMod(p.small, uint8(math.Round(min(1, max(0, opacity))*255)))
	SDL3RenderTexture(p.sdl, p.small, nil, &FRect{X: float32(dst.X), Y: float32(dst.Y), W: float32(dst.W), H: float32(dst.H)})
	setColor(p.sdl, border)
	SDL3RenderRect(p.sdl, FRect{X: float32(dst.X) - 1, Y: float32(dst.Y) - 1, W: float32(dst.W) + 2, H: float32(dst.H) + 2})
}

func (p *preview) destroyTextures() {
	if p.small != nil && p.small != p.full {
		SDL3DestroyTexture(p.small)
	}
	SDL3DestroyTexture(p.full)
	p.small, p.full = nil, nil
}

// release frees everything; call before the SDL renderer goes
func (p *preview) release() {
	p.destroyTextures()
	if p.rend != nil {
		p.rend.Destroy()
		p.rend = nil
	}
}
