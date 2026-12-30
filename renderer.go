package main

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type texCacheKey struct {
	text  string
	font  uintptr // font pointer as identity
	color Color
}

type texCacheEntry struct {
	tex  *Texture
	w, h float32
}

type Renderer struct {
	renderer      *SDLRenderer
	theme         Theme
	unit          int32
	pad           int32
	statusH       int32 // height of modifier status bar
	legendRows    int   // legend lines (0 = none)
	flashText     string
	flashEnd      time.Time
	notice        string // longer message, e.g. Caps Lock
	noticeEnd     time.Time
	texCache      map[texCacheKey]texCacheEntry
	dirtyFrames   int // redraw counter for double/triple buffering
	keyShadow     bool
	roundKeys     bool
	shapeTex      map[shapeSpec]*Texture // key and popup shapes
	clockTex      map[clockSpec]*Texture // hold clocks
	cursorText    Color                  // label on HighlightBg
	accentSelText Color                  // selected accent text
	popupBorder   Color
	glyphInk      Color // pad glyphs on plain keys
	padRing       Color // behind brand-colored pad icons: black or white

	// See-through drawing when the compositor has no alpha modifier:
	// frames go to layer, drawn onto the window at layerOpacity (1 = direct)
	layerOpacity   float64
	layer          *Texture
	layerW, layerH int32

	slowDraw time.Duration // test setting: Draw stalls this long
	dump     string        // test setting: each frame written here as a PNG

	fonts
}

// minTextContrast is the WCAG contrast floor for large text. Key labels count as large text.
const minTextContrast = 3.0

func relLuminance(c Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(a, b Color) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// readableText returns want if readable on bg, else black or white
func readableText(want, bg Color) Color {
	if contrastRatio(want, bg) >= minTextContrast {
		return want
	}
	black, white := c(0, 0, 0), c(255, 255, 255)
	if contrastRatio(black, bg) >= contrastRatio(white, bg) {
		return black
	}
	return white
}

// setTextColors runs once per theme change.
// The popup border takes the highlight color that stands out more from the gap color.
func (r *Renderer) setTextColors() {
	t := r.theme
	white := c(255, 255, 255)
	r.cursorText = readableText(white, t.HighlightBg)
	r.accentSelText = readableText(white, t.AccentHighlightBg)
	r.glyphInk = steadyGlyph(t)
	r.padRing = padRing(t)
	r.popupBorder = t.HighlightBg
	if contrastRatio(t.HighlightBorder, t.Bg) > contrastRatio(t.HighlightBg, t.Bg) {
		r.popupBorder = t.HighlightBorder
	}
}

// flashColor is the theme's blink color, else the cursor fill 45% toward white
func flashColor(t Theme) Color {
	if t.FlashBg != (Color{}) {
		return t.FlashBg
	}
	mix := func(v uint8) uint8 { return uint8(float64(v) + (255-float64(v))*0.45 + 0.5) }
	h := t.HighlightBg
	return Color{R: mix(h.R), G: mix(h.G), B: mix(h.B), A: 255}
}

// shadowColor is the theme's shadow, else Bg at 50% brightness
func shadowColor(t Theme) Color {
	if t.KeyShadow != (Color{}) {
		return t.KeyShadow
	}
	dim := func(v uint8) uint8 { return v / 2 }
	return Color{R: dim(t.Bg.R), G: dim(t.Bg.G), B: dim(t.Bg.B), A: 255}
}

// shadowOffset is in pixels and stays below the key gap
func shadowOffset(unit, pad int32) int32 {
	if pad < 2 {
		return 0
	}
	return min(max(1, unit/40), pad-1)
}

// fonts are opened before the window so its height can be measured
type fonts struct {
	font          *Font
	fontSmall     *Font
	fontGlyph     *Font
	fontBadge     *Font
	hasPromptfont bool // fontGlyph is Promptfont, not the label font

	iconFonts             // on the keys and in the hints, at iconPctMax
	legendIcons iconFonts // in the legend and mouse mode's line: smaller where the legend needs it
	promptPath  string
	glyphSize   int32

	// The settings window's dialog: title, message and choices, and the banner's title; nil in the keyboard
	fontDlgTitle, fontDlgMsg, fontDlgBtn, fontBanner *Font
}

// iconFonts are Promptfont at iconPct percent of fontGlyph, shoulders larger; nil without it
type iconFonts struct {
	fontIcon, fontShoulder *Font
	fontSmallIcon          *Font // the legend's smallIcons
	iconPct                int
	faceInk                int32 // buttonInk, measured when the icon fonts open
}

// Legend icon size range, in percent of the glyph font
const (
	iconPctMax  = 150
	iconPctMin  = 125
	iconPctStep = 5
)

// Bumper icons have half the ink height of face buttons. shoulderBoost brings them near it: at the
// full height they look too big, being wide
var shoulderIcons = map[string]bool{"↘": true, "↙": true, "↰": true, "↱": true, "↜": true, "↝": true,
	iconLStick: true, iconRStick: true}

// smallIcons look small beside the others, so the legend draws them larger: the PlayStation stick clicks and
// the Start and Select with their word under them
var smallIcons = map[string]bool{"⇯": true, "⇰": true, "⇸": true, "⇷": true}

const (
	shoulderBoost       = 1.75
	legendShoulderBoost = 1.55 // beside words the wide icons look larger
	legendSmallBoost    = 1.2
)

// fontPaths finds the label font and Promptfont once: the settings preview
// opens fonts again at each key size, and a search may run fc-match
var fontPaths = sync.OnceValues(func() (string, string) {
	return findFont("DejaVu Sans", "Liberation Sans", "FreeSans"), findPromptFont()
})

func openFonts(unitSize int32) (fonts, error) {
	fontSize := max32(12, int32(float64(unitSize)*0.32))
	glyphSize := max32(12, int32(float64(unitSize)*0.28))

	if err := TTF3Init(); err != nil {
		return fonts{}, err
	}

	fontPath, p := fontPaths()
	if fontPath == "" {
		return fonts{}, errors.New("no suitable font found")
	}
	Debugf("Label font: %s", fontPath)

	font, err := TTF3OpenFont(fontPath, float32(fontSize))
	if err != nil {
		return fonts{}, err
	}
	smallPt, badgePt := smallFontPts(unitSize)
	fontSmall, err := TTF3OpenFont(fontPath, float32(smallPt))
	if err != nil {
		return fonts{}, err
	}

	var fontGlyph *Font
	if p != "" {
		var err error
		if fontGlyph, err = TTF3OpenFont(p, float32(glyphSize)); err != nil {
			Debugf("Promptfont %s failed to load (%v), showing button names", p, err)
		} else {
			Debugf("Promptfont: %s", p)
		}
	} else {
		Debugf("Promptfont not found, showing button names")
	}
	hasPromptfont := fontGlyph != nil
	if fontGlyph == nil {
		fontGlyph, _ = TTF3OpenFont(fontPath, float32(max32(10, fontSize-6)))
	}

	fontBadge, err := TTF3OpenFont(fontPath, float32(badgePt))
	if err != nil {
		return fonts{}, err
	}
	TTF3SetBold(fontBadge)
	f := fonts{font: font, fontSmall: fontSmall, fontGlyph: fontGlyph, fontBadge: fontBadge,
		hasPromptfont: hasPromptfont, promptPath: p, glyphSize: glyphSize}
	if hasPromptfont {
		f.iconFonts = f.openIcons(iconPctMax, false)
		f.legendIcons = f.openIcons(iconPctMax, true)
	}
	return f, nil
}

// openDialogFonts opens the settings dialog's fonts in the label font; on an
// error none are kept
func (f *fonts) openDialogFonts(unit int32) error {
	path, _ := fontPaths()
	var out [4]*Font
	for i, pt := range dialogFontPts(unit) {
		font, err := TTF3OpenFont(path, float32(pt))
		if err != nil {
			for _, o := range out[:i] {
				TTF3CloseFont(o)
			}
			return err
		}
		out[i] = font
	}
	f.fontDlgTitle, f.fontDlgMsg, f.fontDlgBtn, f.fontBanner = out[0], out[1], out[2], out[3]
	return nil
}

// Small text and badge names scale with the key size
func smallFontPts(unit int32) (small, badge int32) {
	return max32(10, unit/4), max32(9, unit/5)
}

// openIcons opens the icon fonts at pct percent of the glyph font. If either fails, neither is kept.
func (f *fonts) openIcons(pct int, legend bool) iconFonts {
	size := float64(f.glyphSize) * float64(pct) / 100
	boost, small := shoulderBoost, 1.0
	if legend {
		boost, small = legendShoulderBoost, legendSmallBoost
	}
	icon, err1 := TTF3OpenFont(f.promptPath, float32(size))
	shoulder, err2 := TTF3OpenFont(f.promptPath, float32(size*boost))
	smallIcon, err3 := TTF3OpenFont(f.promptPath, float32(size*small))
	if err1 != nil || err2 != nil || err3 != nil {
		TTF3CloseFont(icon)
		TTF3CloseFont(shoulder)
		TTF3CloseFont(smallIcon)
		icon, shoulder, smallIcon = nil, nil, nil
	}
	set := iconFonts{fontIcon: icon, fontShoulder: shoulder, fontSmallIcon: smallIcon, iconPct: pct}
	t := *f
	t.iconFonts = set
	set.faceInk = inkHeight(t.iconFont(faceButtonGlyph), []rune(faceButtonGlyph)[0])
	return set
}

// setLegendPct sizes the legend's icons; the keys' icons keep iconPctMax.
// Text is cached by font: after NewRenderer, flush the text cache (the
// settings preview does).
func (f *fonts) setLegendPct(pct int) {
	if !f.hasPromptfont || pct == f.legendIcons.iconPct {
		return
	}
	f.closeLegendIcons()
	f.legendIcons = f.openIcons(pct, true)
}

func (f *fonts) closeLegendIcons() {
	TTF3CloseFont(f.legendIcons.fontIcon)
	TTF3CloseFont(f.legendIcons.fontShoulder)
	TTF3CloseFont(f.legendIcons.fontSmallIcon)
	f.legendIcons = iconFonts{}
}

// forLegend is f with the legend's icons as its icons
func (f fonts) forLegend() fonts {
	f.iconFonts = f.legendIcons
	return f
}

// iconFont falls back to fontGlyph without Promptfont
func (f fonts) iconFont(icon string) *Font {
	font := f.fontIcon
	if shoulderIcons[icon] {
		font = f.fontShoulder
	}
	if smallIcons[icon] {
		font = f.fontSmallIcon
	}
	if font == nil {
		return f.fontGlyph
	}
	return font
}

// Largest icon percent at which the legend fits one line, with full gaps if any percent allows
// that: squeezed gaps run the items together. Else the max.
func iconPct(fits func(pct int, squeeze bool) bool) int {
	for _, squeeze := range []bool{false, true} {
		for pct := iconPctMax; pct >= iconPctMin; pct -= iconPctStep {
			if fits(pct, squeeze) {
				return pct
			}
		}
	}
	return iconPctMax
}

// fitLegend sizes the icons and the legend for a window w wide: the legend's
// lines and height. The keyboard and the settings preview both size by it.
func (f *fonts) fitLegend(cfg Config, daemon bool, w, unit, pad int32) (int, int32) {
	f.setLegendPct(iconPctMax) // fitIcons keeps the last size when the legend is off
	f.fitIcons(cfg, daemon, w, unit, pad)
	return f.legendSpace(cfg, daemon, w, unit, pad)
}

// fitIcons sizes the legend's icons for a window w wide
func (f *fonts) fitIcons(cfg Config, daemon bool, w, unit, pad int32) {
	if !cfg.Theme.Legend || !f.hasPromptfont {
		return
	}
	f.setLegendPct(iconPct(func(pct int, squeeze bool) bool {
		f.setLegendPct(pct)
		return legendOneLine(cfg, daemon, w-2*pad, f.legendMeasure(unit), squeeze)
	}))
}

func NewRenderer(r *SDLRenderer, theme Theme, unitSize, padding int32, f fonts) *Renderer {
	rend := &Renderer{
		renderer:    r,
		theme:       theme,
		unit:        unitSize,
		pad:         padding,
		statusH:     statusHeight(unitSize),
		fonts:       f,
		texCache:    make(map[texCacheKey]texCacheEntry),
		shapeTex:    make(map[shapeSpec]*Texture),
		clockTex:    make(map[clockSpec]*Texture),
		dirtyFrames: 3, // force initial draw
	}
	rend.setTextColors()
	return rend
}

func (r *Renderer) Draw(kb *KeyboardState) {
	if r.dirtyFrames <= 0 {
		return
	}
	// Layer-shell: don't render until configure is received
	if layerShellMode && !IsLayerShellReady() {
		return
	}
	r.dirtyFrames--
	layered := r.beginLayer()
	r.drawFrame(kb)
	if r.dump != "" {
		dumpTarget(r.renderer, r.dump) // before the layer's opacity: the frame as drawn
	}
	if layered {
		r.endLayer()
	}
	if r.slowDraw > 0 {
		time.Sleep(r.slowDraw)
	}
	SDL3RenderPresent(r.renderer)
}

// drawFrame draws the keyboard to the current target: the window, the
// see-through layer, or the settings window's preview
func (r *Renderer) drawFrame(kb *KeyboardState) {
	t := r.theme
	setColor(r.renderer, t.Bg)
	SDL3RenderClear(r.renderer)

	pillsEnd := r.drawModifierBar(kb)

	y := r.pad + r.statusH
	if kb.MouseMode {
		// the strip: the status bar and one legend line, no keys
		r.drawStrip(kb, y)
		if kb.ModeHold && !r.flashing() {
			r.drawHint(kb.KeyHint(), pillsEnd, r.noticeLeft(), true)
		}
		return
	}
	for ri, row := range kb.Layout {
		for ci, key := range row {
			isCursor := ri == kb.CursorRow && ci == kb.CursorCol
			x, w := keySpan(row, ci, r.unit, r.pad)
			r.drawKey(key, x, y, w, isCursor, kb)
		}
		y += r.unit + r.pad
	}
	if r.legendRows > 0 {
		r.drawLegend(kb, y)
	}

	// Accent popup or the hint of a key with a hold
	if kb.AccentPopup != nil {
		r.drawAccentPopup(kb, pillsEnd)
	} else if hint := kb.KeyHint(); hint != nil && !r.flashing() {
		r.drawHint(hint, pillsEnd, r.noticeLeft(), true)
	}
}

// beginLayer draws into the off-screen layer for see-through frames
func (r *Renderer) beginLayer() bool {
	if r.layerOpacity <= 0 || r.layerOpacity >= 1 {
		return false
	}
	w, h := SDL3GetRenderOutputSize(r.renderer)
	if r.layer == nil || r.layerW != w || r.layerH != h {
		SDL3DestroyTexture(r.layer)
		r.layer = SDL3CreateTargetTexture(r.renderer, w, h)
		r.layerW, r.layerH = w, h
	}
	return r.layer != nil && SDL3SetRenderTarget(r.renderer, r.layer)
}

// endLayer draws the layer onto the cleared window at layerOpacity.
// The layer is opaque, so text edges blend and don't fringe.
func (r *Renderer) endLayer() {
	SDL3SetRenderTarget(r.renderer, nil)
	setColor(r.renderer, Color{})
	SDL3RenderClear(r.renderer)
	SDL3SetTextureAlphaMod(r.layer, uint8(math.Round(r.layerOpacity*255)))
	SDL3RenderTexture(r.renderer, r.layer, nil, nil)
}

// MarkDirty signals that the window itself changed: shown, resized or restyled.
// It draws 3 frames, in case the desktop drops the first ones.
func (r *Renderer) MarkDirty() {
	r.dirtyFrames = 3
}

// MarkFrame asks for one frame, for a change on a window that is already up.
// Every frame is drawn whole, so one is enough. Frames already due stay due.
func (r *Renderer) MarkFrame() {
	r.dirtyFrames = max(r.dirtyFrames, 1)
}

// drawModifierBar returns the x where the pills end
func (r *Renderer) drawModifierBar(kb *KeyboardState) int32 {
	var labels []string
	if kb.ShiftActive {
		labels = append(labels, "SHIFT")
	}
	if kb.CapsActive {
		labels = append(labels, "CAPS")
	}
	if kb.CtrlActive {
		labels = append(labels, "CTRL")
	}
	if kb.AltActive {
		labels = append(labels, "ALT")
	}
	if kb.AltGrActive {
		labels = append(labels, "ALTGR")
	}
	if kb.MetaActive {
		labels = append(labels, "SUPER")
	}
	if kb.AltTabHeld {
		labels = append(labels, "ALT-TAB")
	}

	sizes := make([][2]int32, len(labels))
	for i, label := range labels {
		sizes[i][0], sizes[i][1] = TTF3GetStringSize(r.fontSmall, label)
	}
	boxes, x := pillRow(r.pad, r.statusH, sizes)
	for i, label := range labels {
		r.drawPill(label, boxes[i], r.theme.ModifierActiveBg, r.theme.ModifierActiveText)
	}

	// Status flash or notice (right-aligned)
	if text := r.statusMessage(time.Now()); text != "" {
		sw, _ := SDL3GetRenderOutputSize(r.renderer)
		entry := r.cachedText(r.fontSmall, text, r.theme.KeyText)
		if entry.tex != nil {
			dst := FRect{X: float32(sw-r.pad) - entry.w, Y: float32(barTop(r.pad, r.statusH, int32(entry.h))), W: entry.w, H: entry.h}
			SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
		}
	}
	return x
}

// drawPill draws one modifier pill in pill, its label centered
func (r *Renderer) drawPill(label string, pill FRect, bg Color, fg Color) {
	entry := r.cachedText(r.fontSmall, label, fg)
	if entry.tex == nil {
		return
	}
	r.fillShape(pill, pill.H/2, bg)
	dx, dy := (int32(pill.W)-int32(entry.w))/2, (int32(pill.H)-int32(entry.h))/2
	dst := FRect{X: pill.X + float32(dx), Y: pill.Y + float32(dy), W: entry.w, H: entry.h}
	SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
}

// pillHintGap is the room left after the last pill, the same at every size
const pillHintGap = 6

// pillRow lays out pills for labels of the given text sizes from the bar's left,
// and returns where the room after them starts
func pillRow(pad, statusH int32, sizes [][2]int32) ([]FRect, int32) {
	boxes := make([]FRect, len(sizes))
	x := pad
	for i, sz := range sizes {
		var gap int32
		boxes[i], gap = pillBox(x, pad, statusH, sz[0], sz[1])
		x += int32(boxes[i].W) + gap
		if i == len(sizes)-1 {
			x += pillHintGap - gap
		}
	}
	return boxes, x
}

// pillBox is a pill's box for text tw x th, centered in the bar like the hint,
// with padding and the gap to the next pill in step with the text
func pillBox(x, pad, statusH, tw, th int32) (FRect, int32) {
	padX, padY, gap := max32(4, th*3/10), max32(2, th/8), max32(4, th*4/10)
	pw, ph := tw+2*padX, min(th+2*padY, statusH)
	return FRect{X: float32(x), Y: float32(barTop(pad, statusH, ph)), W: float32(pw), H: float32(ph)}, gap
}

// barTop is the top of an item h high on the bar's center line, as the hint places its chips and clock
func barTop(pad, statusH, h int32) int32 { return int32(float32(pad)+float32(statusH)/2) - h/2 }

// cachedText returns a cached texture entry, rasterizing on first use.
func (r *Renderer) cachedText(font *Font, text string, color Color) texCacheEntry {
	if text == "" || font == nil {
		return texCacheEntry{}
	}
	key := texCacheKey{text: text, font: uintptr(unsafe.Pointer(font)), color: color} //nolint:gosec // G103: pointer used as identity key only, not dereferenced
	if entry, ok := r.texCache[key]; ok {
		return entry
	}
	surf, err := TTF3RenderTextBlended(font, text, color)
	if err != nil {
		return texCacheEntry{}
	}
	tex := SDL3CreateTextureFromSurface(r.renderer, surf)
	w := float32(SDL3SurfaceWidth(surf))
	h := float32(SDL3SurfaceHeight(surf))
	SDL3DestroySurface(surf)
	if tex == nil {
		return texCacheEntry{}
	}
	entry := texCacheEntry{tex: tex, w: w, h: h}
	r.texCache[key] = entry
	return entry
}

// keyColors picks a key's fill, border and label color. The cursor look wins over an armed modifier. A modifier sent alone blinks.
func keyColors(t Theme, cursorText Color, key KeyDef, kb *KeyboardState, isCursor, flashed bool) (bg, border, text Color) {
	text = t.KeyText
	switch {
	case flashed && key.IsModifier:
		bg, border = flashColor(t), t.HighlightBorder
		text = readableText(cursorText, bg)
	case isCursor || flashed:
		bg, border, text = t.HighlightBg, t.HighlightBorder, cursorText
	case key.IsModifier && isModActive(key, kb):
		bg, border, text = t.ModifierActiveBg, t.HighlightBorder, t.ModifierActiveText
	case key.IsModifier:
		bg, border = t.ModifierBg, t.KeyBorder
	case strings.HasPrefix(key.Label, "F") && len(key.Label) > 1 && key.Label[1] >= '0' && key.Label[1] <= '9':
		bg, border = t.FnKeyBg, t.KeyBorder
	default:
		bg, border = t.KeyBg, t.KeyBorder
	}
	if t.Borderless {
		border = bg
	}
	return bg, border, text
}

func (r *Renderer) drawKey(key KeyDef, x, y, w int32, isCursor bool, kb *KeyboardState) {
	h := r.unit
	rect := FRect{X: float32(x), Y: float32(y), W: float32(w), H: float32(h)}
	t := r.theme

	flashed := kb.IsFlashed(key)
	bg, border, tc := keyColors(t, r.cursorText, key, kb, isCursor, flashed)

	// Fill, border, shadow (none under cursor or flash)
	shadow := r.keyShadow && !isCursor && !flashed
	r.fillBorderedShape(rect, keyRadius(h), bg, border, 1, shadow)

	label := kb.DisplayLabel(key)
	// Use Promptfont for labels containing its codepoints (e.g. mouse speed icons)
	labelFont := r.font
	if r.fontGlyph != nil && hasPromptfontRune(label) {
		labelFont = r.fontGlyph
	}
	r.renderText(labelFont, r.drawable(labelFont, label), tc, rect, AlignCenter)

	// Shift mark (top-right). The cursor's key keeps it, in its label color.
	if mark := kb.CornerLabel(key); mark != "" {
		hintFont, c := r.fontSmall, t.ModifierText
		if r.fontGlyph != nil && hasPromptfontRune(mark) {
			hintFont = r.fontGlyph
		}
		if isCursor || flashed {
			c = tc
		}
		r.renderText(hintFont, r.drawable(hintFont, mark), c, shiftMarkRect(x, y, w, h, r.roundKeys), AlignTopRight)
	}

	// AltGr mark (bottom-left), the only corner no button icon uses
	if mark := key.AltGrLabel; mark != "" && !kb.AltGrActive {
		c := t.ModifierText
		if isCursor || flashed {
			c = tc
		}
		r.renderText(r.fontSmall, r.drawable(r.fontSmall, mark), c, altGrMarkRect(x, y, w, h, r.roundKeys), AlignBottomLeft)
	}

	// Pad icons: one glyph color on plain keys, the label color on the cursor, blink and armed keys
	ink := keyGlyphInk(r.glyphInk, tc, litKey(key, kb, isCursor, flashed))

	// Pad badge: icon, or a name chip (top-left)
	if b, ok := kb.Badges[key.Code]; ok {
		if b.Icon != "" && r.hasPromptfont {
			r.renderPadIcon(b.Icon, b, ink, cornerRect(x, y, w, h, r.roundKeys), AlignBottomRight, markMax(h))
		} else {
			r.drawKeyBadge(b, x, y, w, bg)
		}
	}

	// A clock in the cursor's key, top left: holding it does something else.
	// In the label's color, readable on every key state.
	if isCursor && kb.HasHold(key) {
		inset := int32(markInset(h, r.roundKeys))
		r.drawClock(x+inset, y+inset, keyClockSize(h, r.buttonInk()), tc, kb.HoldFill())
	}

	// Controller glyph (bottom-right)
	if g, ok := kb.Glyphs[key.Code]; ok && r.fontGlyph != nil {
		// No Promptfont: show the button name
		corner := cornerRect(x, y, w, h, r.roundKeys)
		if r.hasPromptfont {
			r.renderIconMax(g.Glyph, ink, corner, AlignBottomRight, markMax(h))
		} else {
			r.renderText(r.fontGlyph, r.drawable(r.fontGlyph, g.Text), ink, corner, AlignBottomRight)
		}
	}
}

// roundInset moves every corner mark of a rounded key inside the corner's arc
// (its 45 degree point is 0.293 of the radius in; 0.3 is used). Square keys get none.
func roundInset(h int32, round bool) float32 {
	if !round {
		return 0
	}
	return keyRadius(h) * 0.3
}

// markInset keeps the hold clock off the border and inside a rounded corner
func markInset(h int32, round bool) float32 {
	return float32(max32(2, h/24)) + roundInset(h, round)
}

// wholeInset is roundInset rounded up to whole pixels: text and icons at a fraction of a pixel
// blur, and rounding down could put them back on the arc
func wholeInset(h int32, round bool) float32 {
	return float32(math.Ceil(float64(roundInset(h, round))))
}

// shiftMarkRect is the box the Shift mark is right-aligned in, top right
func shiftMarkRect(x, y, w, h int32, round bool) FRect {
	in := wholeInset(h, round)
	return FRect{X: float32(x), Y: float32(y) + in, W: float32(w-4) - in, H: float32(h) - in}
}

// altGrMarkRect is the box the AltGr mark is aligned in, bottom left
func altGrMarkRect(x, y, w, h int32, round bool) FRect {
	in := wholeInset(h, round)
	return FRect{X: float32(x+4) + in, Y: float32(y), W: float32(w-4) - in, H: float32(h-2) - in}
}

// cornerRect is the box a bottom-right icon (pad badge, controller glyph) is aligned in
func cornerRect(x, y, w, h int32, round bool) FRect {
	in := wholeInset(h, round)
	return FRect{X: float32(x), Y: float32(y), W: float32(w-3) - in, H: float32(h-3) - in}
}

// chipInset places a name chip in from the key's top-left corner
func chipInset(h int32, round bool) int32 {
	return max32(3, h/14) + int32(wholeInset(h, round))
}

// faceButtonGlyph is Promptfont's A. Every face button is the same circle,
// so its ink is the size the clocks match.
const faceButtonGlyph = "\u21d3"

// buttonInk is how tall a face button icon's ink is, as the keys and the
// legend draw it; 0 without Promptfont
func (f fonts) buttonInk() int32 {
	if !f.hasPromptfont {
		return 0
	}
	return f.faceInk
}

// inkHeight is a glyph's ink height in whole pixels; 0 if it has none
func inkHeight(font *Font, r rune) int32 {
	ink, ok := TTF3GlyphInk(font, r)
	if !ok {
		return 0
	}
	return int32(math.Round(float64(ink.MaxY - ink.MinY)))
}

// keyClockSize is the key clock's width: as tall as a face button, like
// the glyph in the other corner, no more than markMax; without Promptfont
// a fifth of the key, at least 11 px
func keyClockSize(h, buttonInk int32) int32 {
	if buttonInk > 0 {
		return min(buttonInk, int32(markMax(h)))
	}
	return max32(11, h/5)
}

// hintMarkH is the height of the hint's buttons and clock: the legend's
// button size, no taller than the bar; without Promptfont the name chips'
func hintMarkH(buttonInk, chipH, statusH int32) int32 {
	if buttonInk > 0 {
		return min(buttonInk, statusH)
	}
	return chipH
}

func (r *Renderer) drawKeyBadge(b KeyBadge, x, y, w int32, keyBg Color) {
	inset := chipInset(r.unit, r.roundKeys)
	r.drawChip(b, x+inset, y+inset, w-2*inset, keyBg)
}

func (f fonts) chipHeight() int32 {
	_, th := TTF3GetStringSize(f.fontBadge, "X")
	return th + 2
}

func (r *Renderer) drawChip(b KeyBadge, x, y, maxW int32, bg Color) {
	h := r.chipHeight()
	label := r.drawable(r.fontBadge, b.Label)
	tw, _ := TTF3GetStringSize(r.fontBadge, label)
	cw, ok := fitBadge(tw, h, maxW)
	if !ok {
		return
	}
	rect := FRect{X: float32(x), Y: float32(y), W: float32(cw), H: float32(h)}
	chip, text, outline := badgeColors(b, bg, r.theme)
	if outline.A > 0 {
		ring := FRect{X: rect.X - 1, Y: rect.Y - 1, W: rect.W + 2, H: rect.H + 2}
		r.fillShape(ring, ring.H/2, outline)
	}
	r.fillShape(rect, float32(h)/2, chip)
	r.renderText(r.fontBadge, label, text, rect, AlignCenter)
}

// A cut name could name another button (LT to L), so no chip if it doesn't fit
func fitBadge(tw, h, maxW int32) (int32, bool) {
	cw := max32(h*3/4, tw+h/3+2)
	return cw, cw <= maxW
}

// Min contrast of a chip against its key, else a brand chip gets an outline
const badgeMinContrast = 1.3

// badgeColors returns chip, text and outline (zero = none).
// Brand chips keep their color. Neutral ones use the key or modifier fill that stands out more.
func badgeColors(b KeyBadge, keyBg Color, t Theme) (chip, text, outline Color) {
	if b.Color.A > 0 {
		chip = b.Color
		if contrastRatio(chip, keyBg) < badgeMinContrast {
			outline = readableText(w, keyBg)
		}
		return chip, readableText(w, chip), outline
	}
	chip = t.KeyBg
	if contrastRatio(t.ModifierBg, keyBg) > contrastRatio(chip, keyBg) {
		chip = t.ModifierBg
	}
	if contrastRatio(chip, keyBg) < badgeMinContrast {
		chip = readableText(t.KeyText, keyBg)
	}
	return chip, readableText(t.KeyText, chip), Color{}
}

// Alpha of the Bg dim over the keyboard under the popup
const popupDim = 140

func (r *Renderer) drawAccentPopup(kb *KeyboardState, minX int32) {
	accents := kb.AccentPopup.Accents
	sel := kb.AccentPopup.Selected
	row := kb.Layout[kb.CursorRow]

	xo, kw := keySpan(row, kb.CursorCol, r.unit, r.pad)
	ky := r.pad + r.statusH + int32(kb.CursorRow)*(r.unit+r.pad) //nolint:gosec // G115: cursor index fits in int32
	// Raise the popup to make room for the pointer
	tailH := max(6, r.unit/6)
	py := ky - r.unit - r.pad - tailH

	tw := int32(len(accents))*(r.unit+r.pad) + r.pad //nolint:gosec // G115: accent count fits in int32
	pr := FRect{X: float32(xo), Y: float32(py), W: float32(tw), H: float32(r.unit + r.pad*2)}
	keyR := keyRadius(r.unit)
	popupR := keyR + float32(r.pad)

	// Dim the keyboard, then draw the popup with a thick border
	ow, oh := SDL3GetRenderOutputSize(r.renderer)
	dim := r.theme.Bg
	dim.A = popupDim
	setColor(r.renderer, dim)
	SDL3RenderFillRect(r.renderer, FRect{W: float32(ow), H: float32(oh)})
	bw := max(1, min(max(2, r.unit/24), r.pad))
	// Cells are key colored with a border, separated by the gap color
	// (AccentPopupBg is the key color on most themes, so it would not show)
	r.fillBorderedShape(pr, popupR, r.theme.Bg, r.popupBorder, bw, r.keyShadow)

	// Pointer: a triangle from the bottom border down to the cursor key
	cx := float32(xo) + float32(kw)/2
	top := pr.Y + pr.H - float32(bw)
	setColor(r.renderer, r.popupBorder)
	for j := range tailH + bw {
		half := float32(tailH + bw - j)
		SDL3RenderFillRect(r.renderer, FRect{X: cx - half, Y: top + float32(j), W: 2 * half, H: 1})
	}
	r.drawHint(kb.PopupHint, minX, r.noticeLeft(), false)

	ax := xo + r.pad
	for i, accent := range accents {
		ar := FRect{X: float32(ax), Y: float32(py + r.pad), W: float32(r.unit), H: float32(r.unit)}
		if i == sel {
			r.fillShape(ar, keyR, r.theme.AccentHighlightBg)
		} else {
			r.fillBorderedShape(ar, keyR, r.theme.KeyBg, r.theme.KeyBorder, 1, false)
		}
		tc := r.theme.AccentPopupText
		if i == sel {
			tc = r.accentSelText
		}
		label, _ := kb.AccentText(accent)
		r.renderText(r.font, label, tc, ar, AlignCenter)
		ax += r.unit + r.pad
	}
}

// placeHint centers a hint w wide on a screen sw wide, inside left..right,
// and takes the short labels (wShort) when the full ones do not fit. ok is
// false when even the width it took does not fit.
func placeHint(sw, w, wShort, left, right float32) (x float32, short, ok bool) {
	if left+w > right && wShort < w {
		w, short = wShort, true
	}
	x = max(sw/2-w/2, left)
	return min(x, max(left, right-w)), short, left+w <= right
}

// noticeLeft is where the right-aligned notice starts, the hint's right limit
func (r *Renderer) noticeLeft() int32 {
	sw, _ := SDL3GetRenderOutputSize(r.renderer)
	right := sw - r.pad
	if text := r.statusMessage(time.Now()); text != "" {
		tw, _ := TTF3GetStringSize(r.fontSmall, text)
		right -= tw + r.unit/10*3
	}
	return right
}

// Control hints, centered in the status bar between minX and maxX. A key hint
// may start with "Shift+" and have a clock after its button; a label too wide
// for the space takes its short form. An optional hint with no room is not
// drawn; the popup's controls are drawn anyway.
func (r *Renderer) drawHint(items []HintItem, minX, maxX int32, optional bool) {
	type part struct {
		e     texCacheEntry
		chip  *KeyBadge
		chipW int32
		icon  string // a Promptfont button, drawn by its ink as the legend draws it
		iconC Color
		badge KeyBadge
		iconW float32
		clock int // steps filled, for a clock part
		isClk bool
		gap   float32
	}
	t := r.theme
	space := float32(r.unit) / 10
	chipH := r.chipHeight()
	clockH := hintMarkH(r.buttonInk(), chipH, r.statusH)
	iconMax := float32(r.statusH) // the buttons' ink cap, for their width and their drawing
	icon := func(glyph string, c Color) part {
		p := part{icon: glyph, iconC: c}
		if rs := []rune(glyph); len(rs) == 1 {
			if ink, ok := iconInk(r.iconFont(glyph), rs[0]); ok {
				p.iconW = (ink.MaxX - ink.MinX) * inkScale(ink.MaxY-ink.MinY, iconMax)
				return p
			}
		}
		w, _ := TTF3GetStringSize(r.iconFont(glyph), glyph)
		p.iconW = float32(w)
		return p
	}
	width := func(p part) float32 {
		switch {
		case p.chip != nil:
			return float32(p.chipW)
		case p.icon != "":
			return p.iconW
		case p.isClk:
			return float32(clockH)
		}
		return p.e.w
	}
	build := func(short bool) ([]part, float32) {
		var parts []part
		for i, it := range items {
			gap := float32(0)
			if i > 0 {
				gap = space * 3
			}
			if it.Shift {
				parts = append(parts, part{e: r.cachedText(r.fontSmall, "Shift+", t.KeyText), gap: gap})
				gap = space / 2
			}
			// A pad button as the legend shows it: icon or name chip
			var p part
			switch {
			case it.Badge.Label == "" && r.hasPromptfont:
				p = icon(it.Glyph, r.glyphInk)
			case it.Badge.Label == "":
				p.e = r.cachedText(r.fontSmall, r.drawable(r.fontSmall, it.Text), t.KeyText)
			case r.hasPromptfont && it.Badge.Icon != "":
				p = icon(it.Badge.Icon, r.glyphInk)
				p.badge = it.Badge
			default:
				p.chip = &it.Badge
				tw, _ := TTF3GetStringSize(r.fontBadge, r.drawable(r.fontBadge, it.Badge.Label))
				p.chipW, _ = fitBadge(tw, chipH, math.MaxInt32)
			}
			p.gap = gap
			parts = append(parts, p)
			if it.Clock {
				parts = append(parts, part{isClk: true, clock: it.Fill, gap: space / 2})
			}
			label := it.Label
			if short && it.Short != "" {
				label = it.Short
			}
			parts = append(parts, part{e: r.cachedText(r.fontSmall, r.drawable(r.fontSmall, label), t.KeyText), gap: space})
		}
		var w float32
		for _, p := range parts {
			w += p.gap + width(p)
		}
		return parts, w
	}
	sw, _ := SDL3GetRenderOutputSize(r.renderer)
	parts, w := build(false)
	_, wShort := build(true)
	x, short, ok := placeHint(float32(sw), w, wShort, float32(minX+r.pad), float32(maxX))
	if !ok && optional {
		return
	}
	if short {
		parts, _ = build(true)
	}
	mid := float32(r.pad) + float32(r.statusH)/2
	for _, p := range parts {
		x += p.gap
		switch {
		case p.chip != nil:
			r.drawChip(*p.chip, int32(x), int32(mid)-chipH/2, p.chipW, t.Bg)
		case p.icon != "":
			r.renderPadIcon(p.icon, p.badge, p.iconC, FRect{X: x, Y: mid - float32(clockH)/2, W: p.iconW, H: float32(clockH)},
				AlignCenter, iconMax)
		case p.isClk:
			r.drawClock(int32(x), int32(mid)-clockH/2, clockH, t.KeyText, p.clock)
		case p.e.tex != nil:
			dst := FRect{X: x, Y: mid - p.e.h/2, W: p.e.w, H: p.e.h}
			SDL3RenderTexture(r.renderer, p.e.tex, nil, &dst)
		}
		x += width(p)
	}
}

func (f fonts) legendMeasure(unit int32) legendMeasure {
	f = f.forLegend()
	space := max32(2, (unit+5)/10)
	plus, _ := TTF3GetStringSize(f.fontSmall, "+")
	slash, _ := TTF3GetStringSize(f.fontSmall, "/")
	sep := max(plus, slash)
	return legendMeasure{
		chip: func(b KeyBadge) int32 {
			if f.hasPromptfont && b.Icon != "" {
				w, _ := TTF3GetStringSize(f.iconFont(b.Icon), b.Icon)
				if b.Icon == iconLStick || b.Icon == iconRStick { // wide blank sides
					if ink, ok := iconInk(f.iconFont(b.Icon), []rune(b.Icon)[0]); ok {
						w = int32(ink.MaxX-ink.MinX) + 2
					}
				}
				return w
			}
			tw, _ := TTF3GetStringSize(f.fontBadge, f.drawable(f.fontBadge, b.Label))
			w, _ := fitBadge(tw, f.chipHeight(), math.MaxInt32)
			return w
		},
		text: func(s string) int32 {
			w, _ := TTF3GetStringSize(f.fontSmall, s)
			return w
		},
		clock: hintMarkH(f.buttonInk(), f.chipHeight(), f.legendLineH()), clockGap: max32(2, space/2),
		chipGap: sep + max32(2, space/3), textGap: space, itemGap: space * 2, maxGap: unit, sep: sep,
	}
}

// Height of a legend line: its tallest part
func (f fonts) legendLineH() int32 {
	f = f.forLegend()
	_, th := TTF3GetStringSize(f.fontSmall, "Ag")
	_, gh := TTF3GetStringSize(f.fontGlyph, "\u21d3")
	if f.fontIcon != nil {
		gh = max(gh, f.glyphSize*int32(f.iconPct)/100) //nolint:gosec // G115: a percent
	}
	return max(th, gh, f.chipHeight())
}

// Legend lines kept for a window w wide, and their height plus padding
func (f fonts) legendSpace(cfg Config, daemon bool, w, unit, pad int32) (int, int32) {
	if !cfg.Theme.Legend {
		return 0, 0
	}
	n := legendLines(cfg, cfg.Theme.KeyHints, daemon, w-2*pad, f.legendMeasure(unit))
	if n == 0 {
		return 0, 0
	}
	return n, int32(n)*f.legendLineH() + pad //nolint:gosec // G115: a few lines
}

// drawLegend drops lines past the kept ones. An item too wide shows its buttons only.
func (r *Renderer) drawLegend(kb *KeyboardState, y int32) {
	m := r.legendMeasure(r.unit)
	lineH := r.legendLineH()
	sw, _ := SDL3GetRenderOutputSize(r.renderer)
	maxW := sw - 2*r.pad
	if maxW <= 0 { // no size yet
		return
	}
	lines, m := layoutLegend(kb.Legend, maxW, m)
	lines = lines[:min(len(lines), r.legendRows)]
	m = m.spread(lines, maxW)
	for i, line := range lines {
		r.drawLegendLine(line, m, y+int32(i)*lineH, sw) //nolint:gosec // G115: a few lines
	}
}

// drawStrip draws mouse mode's one line, the items that fit
func (r *Renderer) drawStrip(kb *KeyboardState, y int32) {
	sw, _ := SDL3GetRenderOutputSize(r.renderer)
	maxW := sw - 2*r.pad
	if maxW <= 0 {
		return
	}
	line, m := stripLine(kb.MouseLegend, maxW, r.legendMeasure(r.unit))
	r.drawLegendLine(line, m.spread([][]LegendItem{line}, maxW), y, sw)
}

// drawLegendLine draws one wrapped line, centered, with its top at y
func (r *Renderer) drawLegendLine(line []LegendItem, m legendMeasure, y, sw int32) {
	keys := r.fonts
	r.fonts = keys.forLegend()
	defer func() { r.fonts = keys }()
	t := r.theme
	lineH := r.legendLineH()
	chipH := r.chipHeight()
	maxW := sw - 2*r.pad
	x := max32(r.pad, (sw-lineWidth(line, maxW, m))/2)
	mid := y + lineH/2
	for _, it := range line {
		for j, c := range it.Chips {
			if j > 0 {
				sep := "/"
				if it.Combo {
					sep = "+"
				}
				r.renderText(r.fontSmall, sep, t.KeyText,
					FRect{X: float32(x), Y: float32(mid - lineH/2), W: float32(m.chipGap), H: float32(lineH)}, AlignCenter)
				x += m.chipGap
			}
			w := m.chip(c)
			if r.hasPromptfont && c.Icon != "" {
				r.renderPadIcon(c.Icon, c, r.glyphInk,
					FRect{X: float32(x), Y: float32(mid - lineH/2), W: float32(w), H: float32(lineH)}, AlignCenter, 0)
			} else {
				r.drawChip(c, x, mid-chipH/2, w, t.Bg)
			}
			x += w
		}
		if it.Clock {
			x += m.clockGap
			r.drawClock(x, mid-m.clock/2, m.clock, t.KeyText, 0)
			x += m.clock
		}
		if !tooWide(it, maxW, m) {
			x += m.textGap
			w := m.text(it.Text)
			r.renderText(r.fontSmall, it.Text, t.KeyText,
				FRect{X: float32(x), Y: float32(mid - lineH/2), W: float32(w), H: float32(lineH)}, AlignCenter)
			x += w
		}
		x += m.itemGap
	}
}

type TextAlign int

const (
	AlignCenter TextAlign = iota
	AlignTopRight
	AlignBottomRight
	AlignBottomLeft
	AlignLeft  // left edge, centered up and down
	AlignRight // right edge, centered up and down
)

func (r *Renderer) renderText(font *Font, text string, color Color, rect FRect, align TextAlign) {
	entry := r.cachedText(font, text, color)
	if entry.tex == nil {
		return
	}

	var dst FRect
	switch align {
	case AlignCenter:
		dst = FRect{
			X: rect.X + (rect.W-entry.w)/2,
			Y: rect.Y + (rect.H-entry.h)/2,
			W: entry.w, H: entry.h,
		}
	case AlignTopRight:
		dst = FRect{
			X: rect.X + rect.W - entry.w,
			Y: rect.Y + 2,
			W: entry.w, H: entry.h,
		}
	case AlignBottomRight:
		dst = FRect{
			X: rect.X + rect.W - entry.w,
			Y: rect.Y + rect.H - entry.h,
			W: entry.w, H: entry.h,
		}
	case AlignBottomLeft:
		dst = FRect{X: rect.X, Y: rect.Y + rect.H - entry.h, W: entry.w, H: entry.h}
	case AlignLeft:
		dst = FRect{X: rect.X, Y: rect.Y + (rect.H-entry.h)/2, W: entry.w, H: entry.h}
	case AlignRight:
		dst = FRect{X: rect.X + rect.W - entry.w, Y: rect.Y + (rect.H-entry.h)/2, W: entry.w, H: entry.h}
	}
	SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
}

// markMax is the tallest a Promptfont mark on a key may be: a third of the
// key, so on small keys marks do not cover the label
func markMax(h int32) float32 { return float32(h) / 3 }

// inkScale shrinks ink taller than maxH to fit; maxH 0 means no limit
func inkScale(inkH, maxH float32) float32 {
	if maxH <= 0 || inkH <= maxH {
		return 1
	}
	return maxH / inkH
}

// renderIconMax places an icon by its ink, not its line box, so all heights sit
// alike, with the ink no taller than maxH (0: no limit)
func (r *Renderer) renderIconMax(icon string, color Color, rect FRect, align TextAlign, maxH float32) {
	r.renderIconOn(icon, color, Color{}, rect, align, maxH)
}

// iconInk is an icon's ink. Promptfont's L and R sticks report a taller box
// than they draw, each to another side: the stick with no letter has the same ring.
func iconInk(font *Font, r rune) (GlyphInk, bool) {
	if r == '⇋' || r == '⇌' {
		r = '⇍'
	}
	return TTF3GlyphInk(font, r)
}

// wordDrop is how far down Start and Select go for their button, not the word
// under it, to be level with the other icons; never out of a line h tall
func wordDrop(icon string, inkH, h float32) float32 {
	if icon != "⇸" && icon != "⇷" {
		return 0
	}
	return max(0, min(inkH*0.17, (h-inkH)/2)) // the word and its gap are a third of the ink
}

// renderIconOn is renderIconMax over a disc in under (none when under is zero)
func (r *Renderer) renderIconOn(icon string, color, under Color, rect FRect, align TextAlign, maxH float32) {
	font := r.iconFont(icon)
	entry := r.cachedText(font, icon, color)
	if entry.tex == nil {
		return
	}
	dst, disc, ok := placeIcon(font, icon, entry.w, entry.h, rect, align, maxH)
	if !ok {
		r.renderText(font, icon, color, rect, align)
		return
	}
	if under.A > 0 {
		r.fillDisc(disc, under)
	}
	SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
}

// placeIcon is where an icon's w x h texture and the disc under it go in rect;
// not ok when the icon has no ink to go by
func placeIcon(font *Font, icon string, w, h float32, rect FRect, align TextAlign, maxH float32) (dst, disc FRect, ok bool) {
	rs := []rune(icon)
	if len(rs) != 1 {
		return dst, disc, false
	}
	ink, ok := iconInk(font, rs[0])
	if !ok {
		return dst, disc, false
	}
	if align == AlignCenter {
		inkH := ink.MaxY - ink.MinY
		rect.Y += wordDrop(icon, inkH*inkScale(inkH, maxH), rect.H)
	}
	dst, disc = iconRects(rect, w, h, float32(TTF3FontAscent(font)), ink, align, maxH)
	return dst, disc, true
}

// iconRects is where an icon's texture goes and the disc under it, at the same scale
func iconRects(rect FRect, w, h, asc float32, ink GlyphInk, align TextAlign, maxH float32) (dst, disc FRect) {
	dst = iconRect(rect, w, h, asc, ink, align, maxH)
	return dst, padDisc(dst, asc, ink, inkScale(ink.MaxY-ink.MinY, maxH))
}

// padDisc is the disc under an icon drawn at dst: its ink box and 1 px more on each side, an even
// number of pixels across so it rasters as a circle
func padDisc(dst FRect, asc float32, ink GlyphInk, s float32) FRect {
	w, h := (ink.MaxX-ink.MinX)*s, (ink.MaxY-ink.MinY)*s
	d := 2 * float32(math.Round(float64(max(w, h)+2)/2))
	cx, cy := dst.X+ink.MinX*s+w/2, dst.Y+(asc-ink.MaxY)*s+h/2
	return FRect{X: cx - d/2, Y: cy - d/2, W: d, H: d}
}

// fillDisc fills a circle in rect, round whatever the key style
func (r *Renderer) fillDisc(rect FRect, col Color) {
	r.drawShape(rect.X, rect.Y, shapeSpec{W: int32(rect.W), H: int32(rect.H), Radius: rect.W / 2, Bg: col})
}

// iconRect is inkRect with the glyph scaled so its ink is no taller than
// maxH (0: no limit)
func iconRect(rect FRect, w, h, asc float32, ink GlyphInk, align TextAlign, maxH float32) FRect {
	s := inkScale(ink.MaxY-ink.MinY, maxH)
	ink = GlyphInk{ink.MinX * s, ink.MaxX * s, ink.MinY * s, ink.MaxY * s}
	return inkRect(rect, w*s, h*s, asc*s, ink, align)
}

// inkRect places a glyph's texture in rect by its ink.
// Face button icons leave a few pixels right of their ink.
func inkRect(rect FRect, w, h, asc float32, ink GlyphInk, align TextAlign) FRect {
	inkTop, inkBot := asc-ink.MaxY, asc-ink.MinY
	dst := FRect{W: w, H: h}
	switch align {
	case AlignCenter:
		dst.X = rect.X + rect.W/2 - (ink.MinX+ink.MaxX)/2
		dst.Y = rect.Y + rect.H/2 - (inkTop+inkBot)/2
	case AlignTopRight, AlignBottomRight:
		dst.X = rect.X + rect.W - ink.MaxX
		dst.Y = rect.Y + rect.H - inkBot
	case AlignBottomLeft:
		dst.X = rect.X - ink.MinX
		dst.Y = rect.Y + rect.H - inkBot
	case AlignRight:
		dst.X = rect.X - ink.MaxX + rect.W
		dst.Y = rect.Y + (rect.H-inkTop-inkBot)/2
	case AlignLeft:
		dst.X = rect.X - ink.MinX
		dst.Y = rect.Y + (rect.H-inkTop-inkBot)/2
	}
	return dst
}

func (r *Renderer) SetTheme(t Theme) {
	r.theme = t
	r.setTextColors()
	r.flushTexCache()
	r.Flash(themeTitle(t.Name))
}

func (r *Renderer) flushTexCache() {
	for k, entry := range r.texCache {
		if entry.tex != nil {
			SDL3DestroyTexture(entry.tex)
		}
		delete(r.texCache, k)
	}
	r.flushShapeCache()
	r.flushClockCache()
}

func (r *Renderer) flashing() bool {
	return r.flashText != "" && time.Now().Before(r.flashEnd)
}

func (r *Renderer) Flash(text string) {
	r.flashText = text
	r.flashEnd = time.Now().Add(2 * time.Second)
	r.MarkDirty()
}

// A flash covers the notice while it lasts
func (r *Renderer) Notice(text string, end time.Time) {
	r.notice = text
	r.noticeEnd = end
	r.MarkDirty()
}

func (r *Renderer) statusMessage(now time.Time) string {
	if r.flashText != "" && now.Before(r.flashEnd) {
		return r.flashText
	}
	if r.notice != "" && now.Before(r.noticeEnd) {
		return r.notice
	}
	return ""
}

func (r *Renderer) Destroy() {
	r.flushTexCache()
	SDL3DestroyTexture(r.layer)
	r.layer = nil
	r.closeFonts()
}

func (f fonts) closeFonts() {
	f.closeLegendIcons()
	for _, font := range []*Font{f.font, f.fontSmall, f.fontGlyph, f.fontBadge, f.fontIcon, f.fontShoulder, f.fontSmallIcon,
		f.fontDlgTitle, f.fontDlgMsg, f.fontDlgBtn, f.fontBanner} {
		if font != nil {
			TTF3CloseFont(font)
		}
	}
}

func CalcUnitSize(layout [][]KeyDef, screenWidth int32, cfg Config) int32 {
	if cfg.Keys.UnitSize > 0 {
		return max32(minUnitSize, int32(min(cfg.Keys.UnitSize, maxUnitSize))) //nolint:gosec // G115: capped
	}
	var maxUnits float64
	for _, row := range layout {
		ru := 0.0
		for _, k := range row {
			ru += k.Width
		}
		maxUnits = max(maxUnits, ru)
	}
	scale := float64(cfg.Keys.Scale) / 100.0
	if scale <= 0 {
		scale = 0.70
	}
	target := float64(screenWidth) * scale
	pad := float64(cfg.Keys.Padding)
	// A row is maxUnits pitches of unit+pad plus one pad, so it fits target at any padding
	if maxUnits == 0 {
		return minUnitSize // no keys
	}
	unit := math.Floor((target-pad)/maxUnits) - pad
	return max32(minUnitSize, int32(min(unit, maxUnitSize)))
}

// Key sizes allowed. Below 40 px the fonts stop shrinking and the keys go
// out of proportion.
const (
	minUnitSize = 40
	maxUnitSize = 1000
)

// A key w units wide covers the w-1 gaps inside it, so rows end at the same x
func keySpan(row []KeyDef, i int, unit, pad int32) (int32, int32) {
	var before float64
	for _, k := range row[:i] {
		before += k.Width
	}
	pitch := float64(unit + pad)
	x0 := int32(math.Round(before * pitch))
	x1 := int32(math.Round((before + row[i].Width) * pitch))
	return pad + x0, x1 - x0 - pad
}

// statusHeight is the modifier bar's height at a key size
func statusHeight(unit int32) int32 { return max32(20, int32(float64(unit)*0.4)) }

// keyboardSize is the keyboard's key size, gaps and window size (before the
// legend) on a monitor monW wide
func keyboardSize(layout [][]KeyDef, monW int32, cfg Config) (unit, pad, w, h int32) {
	unit = CalcUnitSize(layout, monW, cfg)
	pad = int32(cfg.Keys.Padding) //nolint:gosec // G115: padding fits in int32
	w, h = CalcWindowSize(layout, unit, pad, statusHeight(unit))
	return unit, pad, w, h
}

func CalcWindowSize(layout [][]KeyDef, unit, pad, statusH int32) (int32, int32) {
	var maxW int32
	for _, row := range layout {
		if len(row) == 0 {
			continue
		}
		x, w := keySpan(row, len(row)-1, unit, pad)
		maxW = max(maxW, x+w+pad)
	}
	h := pad + statusH + int32(len(layout))*(unit+pad) //nolint:gosec // G115: layout row count fits in int32
	return maxW, h
}

func setColor(r *SDLRenderer, c Color) {
	SDL3SetRenderDrawColor(r, c)
}

func isModActive(key KeyDef, kb *KeyboardState) bool {
	switch key.ModifierType {
	case "shift":
		return kb.ShiftActive
	case "caps":
		return kb.CapsActive
	case "ctrl":
		return kb.CtrlActive
	case "alt":
		return kb.AltActive
	case "altgr":
		return kb.AltGrActive
	case "meta":
		return kb.MetaActive
	}
	return false
}

// ASCII stand-ins for symbols the label font may lack; "" draws nothing
var asciiFallback = map[string]string{
	"\u2715":       "X", // PlayStation badges: cross, circle, square, triangle
	"\u25cb":       "O",
	"\u25a1":       "[]",
	"\u25b3":       "/\\",
	"\u2212":       "-",   // minus: select on Nintendo and 8BitDo pads
	"\u25c0\u25b6": "< >", // popup hint: d-pad left and right
	"\u27F9":       "M+",  // mouse speed up (Shift+Up)
	"\u27FE":       "M-",  // mouse speed down (Shift+Down)
	"\u2699":       "",    // Theme key gear; the key says Theme anyway
	textDpad:       "D-pad",
}

// drawable returns s if font has every character, else its ASCII fallback
func (f fonts) drawable(font *Font, s string) string {
	if font == nil {
		return s
	}
	return fallbackText(s, func(c rune) bool { return TTF3FontHasGlyph(font, c) })
}

func fallbackText(s string, has func(rune) bool) string {
	for _, c := range s {
		if c != ' ' && !has(c) {
			if a, ok := asciiFallback[s]; ok {
				return a
			}
			return s
		}
	}
	return s
}

// hasPromptfontRune returns true if the string contains codepoints from
// Promptfont's mapped range (U+2600-U+27FF).
func hasPromptfontRune(s string) bool {
	for _, r := range s {
		if r >= 0x2600 && r <= 0x27FF {
			return true
		}
	}
	return false
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// glyphFills are where pad glyphs sit unlit: the plain key fills, and the background under the
// status bar hint and the legend
func glyphFills(t Theme) []Color { return []Color{t.KeyBg, t.ModifierBg, t.FnKeyBg, t.Bg} }

// glyphStep is GlyphColor moved i percent of the way to KeyText
func glyphStep(t Theme, i int) Color {
	g, k, f := t.GlyphColor, t.KeyText, float64(i)/100
	mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*f + 0.5) }
	return Color{R: mix(g.R, k.R), G: mix(g.G, k.G), B: mix(g.B, k.B), A: 255}
}

// readsOn reports whether c reads 3:1 on every one of fills
func readsOn(c Color, fills []Color) bool {
	for _, f := range fills {
		if contrastRatio(c, f) < 3 {
			return false
		}
	}
	return true
}

// steadyGlyph is the theme's one pad glyph color: GlyphColor, moved toward KeyText in 1% steps
// only until it reads 3:1 on every glyph fill
func steadyGlyph(t Theme) Color {
	fills := glyphFills(t)
	for i := range 101 {
		if c := glyphStep(t, i); readsOn(c, fills) {
			return c
		}
	}
	return t.KeyText
}

// litKey reports whether a key is drawn in a state color (cursor, blink, armed modifier), as
// keyColors picks its fill; its pad glyph then takes the label color
func litKey(key KeyDef, kb *KeyboardState, isCursor, flashed bool) bool {
	return isCursor || flashed || (key.IsModifier && isModActive(key, kb))
}

// keyGlyphInk is a key's pad glyph color: the theme's steady glyph color on plain keys, the
// label color on the cursor, blink and armed keys, whose fills the glyph color was not picked for
func keyGlyphInk(steady, label Color, lit bool) Color {
	if lit {
		return label
	}
	return steady
}

// padRing is the theme's one color behind brand-colored pad icons: black or white, whichever
// reads better on the keys
func padRing(t Theme) Color {
	black, white := c(0, 0, 0), c(255, 255, 255)
	if contrastRatio(black, t.KeyBg) > contrastRatio(white, t.KeyBg) {
		return black
	}
	return white
}

// padIconColors is a pad icon's fill and ring: a brand color keeps its color with ring, the
// theme's black or white, behind it; others take ink and no ring
func padIconColors(b KeyBadge, ink, ring Color) (fill, under Color) {
	if b.Color.A == 0 {
		return ink, Color{}
	}
	return b.Color, ring
}

// ringOffsets draw a 1 px ring: the mark at each of the eight neighbors, then the mark on top
var ringOffsets = [8][2]float32{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}

// renderPadIcon draws a pad icon in its fill. A brand-colored one sits on a disc in the theme's
// ring color: Promptfont's face buttons are discs with the letter cut out, so the letter and a
// 1 px rim show in that color.
func (r *Renderer) renderPadIcon(icon string, b KeyBadge, ink Color, rect FRect, align TextAlign, maxH float32) {
	fill, under := padIconColors(b, ink, r.padRing)
	r.renderIconOn(icon, fill, under, rect, align, maxH)
}

// renderRingedText is renderText with a 1 px ring (none when ring is zero)
func (r *Renderer) renderRingedText(font *Font, text string, fill, ring Color, rect FRect, align TextAlign) {
	if ring.A > 0 {
		for _, d := range ringOffsets {
			r.renderText(font, text, ring, FRect{X: rect.X + d[0], Y: rect.Y + d[1], W: rect.W, H: rect.H}, align)
		}
	}
	r.renderText(font, text, fill, rect, align)
}
