package main

import (
	"errors"
	"math"
	"strings"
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
	renderer       *SDLRenderer
	theme          Theme
	unit           int32
	pad            int32
	statusH        int32 // height of modifier status bar
	legendRows     int   // lines kept for the legend under the keys (0: none)
	flashText      string
	flashGlyphText string // rendered with Promptfont, placed before flashText
	flashEnd       time.Time
	notice         string // a longer message (Caps Lock); a flash covers it while it lasts
	noticeEnd      time.Time
	texCache       map[texCacheKey]texCacheEntry
	dirtyFrames    int                    // redraw counter for double/triple buffering
	keyShadow      bool                   // draw a drop shadow under keys and the accent popup
	roundKeys      bool                   // key_style = rounded
	shapeTex       map[shapeSpec]*Texture // rasterized key, pill and popup shapes
	cursorText     Color                  // label on HighlightBg; see readableText
	accentSelText  Color                  // selected accent on AccentHighlightBg
	popupBorder    Color                  // accent popup border; see setTextColors

	// See-through drawing for layer surfaces without a compositor alpha
	// modifier: frames go to layer, which is drawn onto the cleared window
	// with layerOpacity as alpha. 1 = draw straight to the window.
	layerOpacity   float64
	layer          *Texture
	layerW, layerH int32

	slowDraw time.Duration // test setting: each Draw stalls this long, like a slow Present

	fonts // see openFonts
}

// minTextContrast is the WCAG contrast floor for large text. Key labels
// count as large text.
const minTextContrast = 3.0

// relLuminance is the WCAG relative luminance of c, 0 (black) to 1 (white).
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

// contrastRatio is the WCAG contrast ratio of a and b, 1 to 21.
func contrastRatio(a, b Color) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// readableText returns want if it reaches minTextContrast on bg. Otherwise
// it returns black or white, whichever contrasts more with bg.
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

// setTextColors picks the highlight text colors for the current theme. The
// cursor label and the selected accent follow the same rule, white unless it
// is unreadable, so the two match. The popup border uses whichever highlight
// color stands out more from the popup background (the gap color). It runs
// once per theme change, so drawing reads stored colors.
func (r *Renderer) setTextColors() {
	t := r.theme
	white := c(255, 255, 255)
	r.cursorText = readableText(white, t.HighlightBg)
	r.accentSelText = readableText(white, t.AccentHighlightBg)
	r.popupBorder = t.HighlightBg
	if contrastRatio(t.HighlightBorder, t.Bg) > contrastRatio(t.HighlightBg, t.Bg) {
		r.popupBorder = t.HighlightBorder
	}
}

// flashColor returns the theme's blink color, or one derived from the cursor
// fill: 45% of the way to white.
func flashColor(t Theme) Color {
	if t.FlashBg != (Color{}) {
		return t.FlashBg
	}
	mix := func(v uint8) uint8 { return uint8(float64(v) + (255-float64(v))*0.45 + 0.5) }
	h := t.HighlightBg
	return Color{R: mix(h.R), G: mix(h.G), B: mix(h.B), A: 255}
}

// shadowColor returns the theme's key shadow color, or one derived from Bg
// (50% brightness, fully opaque) when the theme does not set it.
func shadowColor(t Theme) Color {
	if t.KeyShadow != (Color{}) {
		return t.KeyShadow
	}
	dim := func(v uint8) uint8 { return v / 2 }
	return Color{R: dim(t.Bg.R), G: dim(t.Bg.G), B: dim(t.Bg.B), A: 255}
}

// shadowOffset returns how far below a key its shadow reaches, in pixels.
// Kept below the key gap so it never touches the next row; 0 means no shadow.
func shadowOffset(unit, pad int32) int32 {
	if pad < 2 {
		return 0
	}
	return min(max(1, unit/40), pad-1)
}

// fonts are the renderer's fonts, opened before the window so its height
// can be measured.
type fonts struct {
	font          *Font
	fontSmall     *Font
	fontGlyph     *Font
	fontBadge     *Font // bold, small: button badges on keys
	hasPromptfont bool  // fontGlyph is Promptfont, not the label font fallback

	// pad icons on keys and in the legend: Promptfont at iconPct percent of
	// fontGlyph, the shoulder buttons larger (see iconFont); nil without it
	fontIcon, fontShoulder *Font
	iconPct                int
	promptPath             string
	glyphSize              int32
}

// Pad icons are iconPctMax percent of the glyph font, down to iconPctMin
// when that keeps the legend on one line (see fitIcons).
const (
	iconPctMax  = 150
	iconPctMin  = 125
	iconPctStep = 5
)

// shoulderIcons are the bumper icons, whose ink is half the height of a
// face button's; shoulderBoost brings them level.
var shoulderIcons = map[string]bool{"↘": true, "↙": true, "↰": true, "↱": true, "↜": true, "↝": true}

const shoulderBoost = 2.0

// openFonts opens the fonts for keys unitSize px wide.
func openFonts(unitSize int32) (fonts, error) {
	fontSize := max32(12, int32(float64(unitSize)*0.32))
	glyphSize := max32(12, int32(float64(unitSize)*0.28))

	if err := TTF3Init(); err != nil {
		return fonts{}, err
	}

	fontPath := findFont("DejaVu Sans", "Liberation Sans", "FreeSans")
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
	p := findPromptFont()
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
	f.setIconPct(iconPctMax)
	return f, nil
}

// smallFontPts sizes the small text (legend, hints, status pills) and the
// bold badge names from the key size, so they keep their share of a key at
// any resolution.
func smallFontPts(unit int32) (small, badge int32) {
	return max32(10, unit/4), max32(9, unit/5)
}

// setIconPct opens the icon fonts at pct percent of the glyph font. If
// either fails, neither is kept, so every icon falls back to fontGlyph
// alike. Only before NewRenderer: the renderer caches text by font.
func (f *fonts) setIconPct(pct int) {
	if !f.hasPromptfont || (pct == f.iconPct && f.fontIcon != nil) {
		return
	}
	TTF3CloseFont(f.fontIcon)
	TTF3CloseFont(f.fontShoulder)
	size := float64(f.glyphSize) * float64(pct) / 100
	icon, err1 := TTF3OpenFont(f.promptPath, float32(size))
	shoulder, err2 := TTF3OpenFont(f.promptPath, float32(size*shoulderBoost))
	if err1 != nil || err2 != nil {
		TTF3CloseFont(icon)
		TTF3CloseFont(shoulder)
		icon, shoulder = nil, nil
	}
	f.fontIcon, f.fontShoulder, f.iconPct = icon, shoulder, pct
}

// iconFont is the font to draw a pad icon in: fontGlyph without Promptfont
// or when an icon font failed to open.
func (f fonts) iconFont(icon string) *Font {
	font := f.fontIcon
	if shoulderIcons[icon] {
		font = f.fontShoulder
	}
	if font == nil {
		return f.fontGlyph
	}
	return font
}

// iconPct picks the icon size: the largest from iconPctMax down to
// iconPctMin at which lines(pct) is one, or iconPctMax when none is, as a
// legend that wraps anyway might as well keep its icons big.
func iconPct(lines func(pct int) int) int {
	for pct := iconPctMax; pct >= iconPctMin; pct -= iconPctStep {
		if lines(pct) <= 1 {
			return pct
		}
	}
	return iconPctMax
}

// fitIcons sizes the icons for a window w wide (see iconPct), before
// NewRenderer. The keys use the legend's size, so a button looks the same
// in both.
func (f *fonts) fitIcons(cfg Config, daemon bool, w, unit, pad int32) {
	if !cfg.Theme.Legend || !f.hasPromptfont {
		return
	}
	f.setIconPct(iconPct(func(pct int) int {
		f.setIconPct(pct)
		return legendLines(cfg, cfg.Theme.KeyHints, daemon, w-2*pad, f.legendMeasure(unit))
	}))
}

// NewRenderer draws with f (see openFonts); it closes them in Destroy.
func NewRenderer(r *SDLRenderer, theme Theme, unitSize, padding int32, f fonts) *Renderer {
	rend := &Renderer{
		renderer:    r,
		theme:       theme,
		unit:        unitSize,
		pad:         padding,
		statusH:     max32(20, int32(float64(unitSize)*0.4)),
		fonts:       f,
		texCache:    make(map[texCacheKey]texCacheEntry),
		shapeTex:    make(map[shapeSpec]*Texture),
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

	t := r.theme
	setColor(r.renderer, t.Bg)
	SDL3RenderClear(r.renderer)

	// Draw modifier status bar
	pillsEnd := r.drawModifierBar(kb)

	// Draw keyboard rows
	y := r.pad + r.statusH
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

	// Accent popup, or the Super hint while the cursor is on an unarmed Super
	if kb.AccentPopup != nil {
		r.drawAccentPopup(kb, pillsEnd)
	} else if kb.CurrentKey().ModifierType == "meta" && !kb.MetaActive && !r.flashing() {
		r.drawHint(kb.SuperHint, pillsEnd)
	}

	if layered {
		r.endLayer()
	}
	if r.slowDraw > 0 {
		time.Sleep(r.slowDraw)
	}
	SDL3RenderPresent(r.renderer)
}

// beginLayer redirects drawing into the off-screen layer when the frame is
// drawn see-through. Returns whether the layer is in use.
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

// endLayer clears the window to fully transparent and draws the layer onto
// it once, with the opacity as alpha. The layer itself is opaque (cleared to
// the theme background), so text edges blend against it and do not fringe.
func (r *Renderer) endLayer() {
	SDL3SetRenderTarget(r.renderer, nil)
	setColor(r.renderer, Color{})
	SDL3RenderClear(r.renderer)
	SDL3SetTextureAlphaMod(r.layer, uint8(math.Round(r.layerOpacity*255)))
	SDL3RenderTexture(r.renderer, r.layer, nil, nil)
}

// MarkDirty signals that the display needs updating.
// Redraws for 3 frames to cover double/triple buffering.
func (r *Renderer) MarkDirty() {
	r.dirtyFrames = 3
}

// drawModifierBar draws the status bar and returns the x where the modifier
// pills end.
func (r *Renderer) drawModifierBar(kb *KeyboardState) int32 {
	// Modifier pills (left-aligned)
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
	if kb.MetaActive {
		labels = append(labels, "SUPER")
	}
	if kb.AltTabHeld {
		labels = append(labels, "ALT-TAB")
	}

	x := r.pad
	tc := r.theme.ModifierActiveText
	for _, label := range labels {
		r.drawPill(label, x, r.pad, r.theme.ModifierActiveBg, tc)
		tw, _ := TTF3GetStringSize(r.fontSmall, label)
		x += tw + 10 + 6
	}

	// Status flash or notice (right-aligned)
	if glyphText, text := r.statusMessage(time.Now()); glyphText != "" || text != "" {
		sw, _ := SDL3GetRenderOutputSize(r.renderer)
		rightEdge := float32(sw - r.pad)

		// Render text part (right-aligned)
		if text != "" {
			entry := r.cachedText(r.fontSmall, text, r.theme.KeyText)
			if entry.tex != nil {
				dst := FRect{X: rightEdge - entry.w, Y: float32(r.pad + 2), W: entry.w, H: entry.h}
				SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
				rightEdge = dst.X - 4
			}
		}

		// Render glyph part (Promptfont, left of text)
		if glyphText != "" {
			entry := r.cachedText(r.fontGlyph, r.drawable(r.fontGlyph, glyphText), r.theme.KeyText)
			if entry.tex != nil {
				dst := FRect{X: rightEdge - entry.w, Y: float32(r.pad + 2), W: entry.w, H: entry.h}
				SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
			}
		}
	}
	return x
}

func (r *Renderer) drawPill(label string, x, y int32, bg Color, fg Color) {
	entry := r.cachedText(r.fontSmall, label, fg)
	if entry.tex == nil {
		return
	}
	pw := int32(entry.w) + 10
	ph := int32(entry.h) + 4
	pill := FRect{X: float32(x), Y: float32(y), W: float32(pw), H: float32(ph)}
	r.fillShape(pill, float32(ph)/2, bg)
	dst := FRect{X: float32(x + 5), Y: float32(y + 2), W: entry.w, H: entry.h}
	SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
}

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

// keyColors picks a key's fill, border and label color. The cursor look wins
// over an armed modifier (the status bar pills show what is armed); a modifier
// sent alone (Super held) blinks in flashColor.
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

	// Fill, border and shadow (no shadow under the highlighted or flashed key)
	shadow := r.keyShadow && !isCursor && !flashed
	r.fillBorderedShape(rect, keyRadius(h), bg, border, 1, shadow)

	// Label
	label := kb.DisplayLabel(key)
	// Use Promptfont for labels containing its codepoints (e.g. mouse speed icons)
	labelFont := r.font
	if r.fontGlyph != nil && hasPromptfontRune(label) {
		labelFont = r.fontGlyph
	}
	r.renderText(labelFont, r.drawable(labelFont, label), tc, rect, AlignCenter)

	// Shift hint (top-right)
	if key.ShiftLabel != "" && !key.IsModifier && !isCursor {
		if !kb.Shifted(key) {
			hintFont := r.fontSmall
			if r.fontGlyph != nil && hasPromptfontRune(key.ShiftLabel) {
				hintFont = r.fontGlyph
			}
			r.renderText(hintFont, r.drawable(hintFont, key.ShiftLabel), t.ModifierText,
				FRect{X: float32(x), Y: float32(y), W: float32(w - 4), H: float32(h)}, AlignTopRight)
		}
	}

	// key_hints = pad: the pad's icon where the glyph goes; text, or pad
	// without Promptfont: a chip with the name (top-left)
	if b, ok := kb.Badges[key.Code]; ok {
		if b.Icon != "" && r.hasPromptfont {
			r.renderIcon(b.Icon, iconColor(b, bg, t),
				FRect{X: float32(x), Y: float32(y), W: float32(w - 3), H: float32(h - 3)}, AlignBottomRight)
		} else {
			r.drawKeyBadge(b, x, y, w, bg)
		}
	}

	// Controller glyph (bottom-right)
	if g, ok := KeyGlyphs[key.Code]; ok && r.fontGlyph != nil {
		// Without Promptfont, fontGlyph is the label font: show the button name
		corner := FRect{X: float32(x), Y: float32(y), W: float32(w - 3), H: float32(h - 3)}
		if r.hasPromptfont {
			r.renderIcon(g.Glyph, t.GlyphColor, corner, AlignBottomRight)
		} else {
			r.renderText(r.fontGlyph, r.drawable(r.fontGlyph, g.Text), t.GlyphColor, corner, AlignBottomRight)
		}
	}
}

// drawKeyBadge draws a button's chip into the top-left corner of a key w
// wide whose fill is keyBg (cursor, blink and armed modifier included).
func (r *Renderer) drawKeyBadge(b KeyBadge, x, y, w int32, keyBg Color) {
	inset := max32(3, r.unit/14)
	r.drawChip(b, x+inset, y+inset, w-2*inset, keyBg)
}

// chipHeight is the height of a name chip.
func (f fonts) chipHeight() int32 {
	_, th := TTF3GetStringSize(f.fontBadge, "X")
	return th + 2
}

// drawChip draws b's name chip with its top-left corner at x, y on a fill
// of bg, if it fits in maxW.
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

// fitBadge gives the width of a chip h high around text tw wide, and false
// when it would not fit in maxW: a cut name could name another button
// (LT to L), so a name that does not fit shows no chip.
func fitBadge(tw, h, maxW int32) (int32, bool) {
	cw := max32(h*3/4, tw+h/3+2)
	return cw, cw <= maxW
}

// iconMinContrast is how far a pad icon in its brand colour must stand out
// from its key; below it the icon takes the theme's glyph colour.
const iconMinContrast = 2.0

// iconColor picks a pad icon's colour on a key filled with keyBg.
func iconColor(b KeyBadge, keyBg Color, t Theme) Color {
	if b.Color.A > 0 && contrastRatio(b.Color, keyBg) >= iconMinContrast {
		return b.Color
	}
	return t.GlyphColor
}

// badgeMinContrast is how far a chip must stand out from its key; below it
// a brand chip gets an outline.
const badgeMinContrast = 1.3

// badgeColors picks a badge's chip, text and outline (zero: none) on a key
// filled with keyBg. A brand chip keeps its colour; a neutral one takes the
// theme's key or modifier fill, whichever stands out more, or the key text
// colour when neither does.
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

// popupDim is the alpha of the Bg layer drawn over the keyboard while the
// accent popup is open.
const popupDim = 140

// drawAccentPopup draws the popup, a pointer down to the key it belongs to,
// and its control hint in the status bar, right of minX.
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

	// Dim the keyboard so the popup reads as a menu over it, then draw the
	// popup with a thick border in a highlight color
	ow, oh := SDL3GetRenderOutputSize(r.renderer)
	dim := r.theme.Bg
	dim.A = popupDim
	setColor(r.renderer, dim)
	SDL3RenderFillRect(r.renderer, FRect{W: float32(ow), H: float32(oh)})
	bw := max(1, min(max(2, r.unit/24), r.pad))
	// Draw the cells like keys on the keyboard: key color with a key border,
	// separated by the gap color. AccentPopupBg is the key color on almost
	// every theme, so cells on it would not show.
	r.fillBorderedShape(pr, popupR, r.theme.Bg, r.popupBorder, bw, r.keyShadow)

	// Pointer: a triangle from the bottom border down to the cursor key
	cx := float32(xo) + float32(kw)/2
	top := pr.Y + pr.H - float32(bw)
	setColor(r.renderer, r.popupBorder)
	for j := range tailH + bw {
		half := float32(tailH + bw - j)
		SDL3RenderFillRect(r.renderer, FRect{X: cx - half, Y: top + float32(j), W: 2 * half, H: 1})
	}
	r.drawHint(kb.PopupHint, minX)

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

// drawHint draws control hints centred in the status bar, kept right of minX
// so they never cover the modifier pills.
func (r *Renderer) drawHint(items []HintItem, minX int32) {
	type part struct {
		e     texCacheEntry
		chip  *KeyBadge // a name chip instead of e, chipW wide
		chipW int32
		gap   float32 // space before this part
	}
	t := r.theme
	space := float32(r.unit) / 10
	chipH := r.chipHeight()
	width := func(p part) float32 {
		if p.chip != nil {
			return float32(p.chipW)
		}
		return p.e.w
	}
	var parts []part
	for i, it := range items {
		gap := float32(0)
		if i > 0 {
			gap = space * 3
		}
		// a pad button as the legend shows it: its icon, or its name chip
		// with key_hints = text or without Promptfont
		var p part
		switch {
		case it.Badge.Label == "" && r.hasPromptfont:
			p.e = r.cachedText(r.fontGlyph, it.Glyph, t.KeyText)
		case it.Badge.Label == "":
			p.e = r.cachedText(r.fontSmall, r.drawable(r.fontSmall, it.Text), t.KeyText)
		case r.hasPromptfont && it.Badge.Icon != "":
			p.e = r.cachedText(r.fontGlyph, it.Badge.Icon, iconColor(it.Badge, t.Bg, t))
		default:
			p.chip = &it.Badge
			tw, _ := TTF3GetStringSize(r.fontBadge, r.drawable(r.fontBadge, it.Badge.Label))
			p.chipW, _ = fitBadge(tw, chipH, math.MaxInt32)
		}
		p.gap = gap
		parts = append(parts, p, part{e: r.cachedText(r.fontSmall, it.Label, t.KeyText), gap: space})
	}
	var w float32
	for _, p := range parts {
		w += p.gap + width(p)
	}
	sw, _ := SDL3GetRenderOutputSize(r.renderer)
	x := max(float32(sw)/2-w/2, float32(minX+r.pad))
	mid := float32(r.pad) + float32(r.statusH)/2
	for _, p := range parts {
		x += p.gap
		switch {
		case p.chip != nil:
			r.drawChip(*p.chip, int32(x), int32(mid)-chipH/2, p.chipW, t.Bg)
		case p.e.tex != nil:
			dst := FRect{X: x, Y: mid - p.e.h/2, W: p.e.w, H: p.e.h}
			SDL3RenderTexture(r.renderer, p.e.tex, nil, &dst)
		}
		x += width(p)
	}
}

// legendMeasure sizes legend parts in these fonts, for keys unit px wide.
func (f fonts) legendMeasure(unit int32) legendMeasure {
	space := max32(2, (unit+5)/10)
	plus, _ := TTF3GetStringSize(f.fontSmall, "+")
	slash, _ := TTF3GetStringSize(f.fontSmall, "/")
	sep := max(plus, slash)
	return legendMeasure{
		chip: func(b KeyBadge) int32 {
			if f.hasPromptfont && b.Icon != "" {
				w, _ := TTF3GetStringSize(f.iconFont(b.Icon), b.Icon)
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
		chipGap: sep + max32(2, space/3), textGap: space, itemGap: space * 2, sep: sep,
	}
}

// legendLineH is the height of one legend line: its tallest part. The
// tallest icon ink (the sticks) is as high as the icon font's size.
func (f fonts) legendLineH() int32 {
	_, th := TTF3GetStringSize(f.fontSmall, "Ag")
	_, gh := TTF3GetStringSize(f.fontGlyph, "\u21d3")
	if f.fontIcon != nil {
		gh = max(gh, f.glyphSize*int32(f.iconPct)/100) //nolint:gosec // G115: a percent
	}
	return max(th, gh, f.chipHeight())
}

// legendSpace is how many lines to keep for the legend in a window w wide,
// and their height with the padding under them. 0, 0 with legend off.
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

// drawLegend draws kb.Legend from y down, each line centred. Lines past the
// kept ones are left out; an item too wide for a line shows its buttons only.
func (r *Renderer) drawLegend(kb *KeyboardState, y int32) {
	t := r.theme
	m := r.legendMeasure(r.unit)
	lineH := r.legendLineH()
	chipH := r.chipHeight()
	sw, _ := SDL3GetRenderOutputSize(r.renderer)
	maxW := sw - 2*r.pad
	if maxW <= 0 { // no size yet
		return
	}
	lines, m := layoutLegend(kb.Legend, maxW, m)
	for i, line := range lines[:min(len(lines), r.legendRows)] {
		x := max32(r.pad, (sw-lineWidth(line, maxW, m))/2)
		mid := y + int32(i)*lineH + lineH/2 //nolint:gosec // G115: a few lines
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
					r.renderIcon(c.Icon, iconColor(c, t.Bg, t),
						FRect{X: float32(x), Y: float32(mid - lineH/2), W: float32(w), H: float32(lineH)}, AlignCenter)
				} else {
					r.drawChip(c, x, mid-chipH/2, w, t.Bg)
				}
				x += w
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
}

type TextAlign int

const (
	AlignCenter TextAlign = iota
	AlignTopRight
	AlignBottomRight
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
	}
	SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
}

// renderIcon draws a pad icon placed by its ink, not its line box, so
// icons of any height sit alike: bottom right on keys, centred in the
// legend.
func (r *Renderer) renderIcon(icon string, color Color, rect FRect, align TextAlign) {
	font := r.iconFont(icon)
	rs := []rune(icon)
	ink, ok := GlyphInk{}, len(rs) == 1
	if ok {
		ink, ok = TTF3GlyphInk(font, rs[0])
	}
	if !ok {
		r.renderText(font, icon, color, rect, align)
		return
	}
	entry := r.cachedText(font, icon, color)
	if entry.tex == nil {
		return
	}
	dst := inkRect(rect, entry.w, entry.h, float32(TTF3FontAscent(font)), ink, align)
	SDL3RenderTexture(r.renderer, entry.tex, nil, &dst)
}

// inkRect places a glyph's texture, w by h, in rect by the glyph's ink,
// around a baseline asc down from the texture's top and a pen position at
// its left edge. Face button icons leave a few pixels right of their ink.
func inkRect(rect FRect, w, h, asc float32, ink GlyphInk, align TextAlign) FRect {
	inkTop, inkBot := asc-ink.MaxY, asc-ink.MinY
	dst := FRect{W: w, H: h}
	switch align {
	case AlignCenter:
		dst.X = rect.X + rect.W/2 - (ink.MinX+ink.MaxX)/2
		dst.Y = rect.Y + rect.H/2 - (inkTop+inkBot)/2
	case AlignTopRight, AlignBottomRight: // no icon goes top right
		dst.X = rect.X + rect.W - ink.MaxX
		dst.Y = rect.Y + rect.H - inkBot
	}
	return dst
}

func (r *Renderer) SetTheme(t Theme) {
	r.theme = t
	r.setTextColors()
	r.flushTexCache()
	r.Flash(t.Name)
}

func (r *Renderer) flushTexCache() {
	for k, entry := range r.texCache {
		if entry.tex != nil {
			SDL3DestroyTexture(entry.tex)
		}
		delete(r.texCache, k)
	}
	r.flushShapeCache()
}

// flashing reports a status flash on screen (the Super hint makes way for it).
func (r *Renderer) flashing() bool {
	return (r.flashText != "" || r.flashGlyphText != "") && time.Now().Before(r.flashEnd)
}

func (r *Renderer) Flash(text string) {
	r.flashText = text
	r.flashGlyphText = ""
	r.flashEnd = time.Now().Add(2 * time.Second)
	r.MarkDirty()
}

// Notice shows text until end. A flash covers it while the flash lasts; the
// notice then comes back for the rest of its time.
func (r *Renderer) Notice(text string, end time.Time) {
	r.notice = text
	r.noticeEnd = end
	r.MarkDirty()
}

// statusMessage is the message the status bar shows at now: the flash, else
// the notice, else nothing.
func (r *Renderer) statusMessage(now time.Time) (glyphText, text string) {
	if (r.flashText != "" || r.flashGlyphText != "") && now.Before(r.flashEnd) {
		return r.flashGlyphText, r.flashText
	}
	if r.notice != "" && now.Before(r.noticeEnd) {
		return "", r.notice
	}
	return "", ""
}

// FlashGlyph renders a Promptfont glyph followed by text in the normal font.
func (r *Renderer) FlashGlyph(glyph string, text string) {
	r.flashGlyphText = glyph
	r.flashText = text
	r.flashEnd = time.Now().Add(2 * time.Second)
	r.MarkDirty()
}

func (r *Renderer) Destroy() {
	r.flushTexCache()
	SDL3DestroyTexture(r.layer)
	r.layer = nil
	r.closeFonts()
}

// closeFonts closes every font that is open.
func (f fonts) closeFonts() {
	for _, font := range []*Font{f.font, f.fontSmall, f.fontGlyph, f.fontBadge, f.fontIcon, f.fontShoulder} {
		if font != nil {
			TTF3CloseFont(font)
		}
	}
}

func CalcUnitSize(layout [][]KeyDef, screenWidth int32, cfg Config) int32 {
	if cfg.Keys.UnitSize > 0 {
		return int32(cfg.Keys.UnitSize) //nolint:gosec // G115: unit size fits in int32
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
	// a row is maxUnits pitches of unit+pad plus one pad (keySpan), so
	// the window stays within target whatever the padding
	unit := math.Floor((target-pad)/maxUnits) - pad
	if unit < 30 {
		unit = 30
	}
	return int32(unit)
}

// keySpan is the x and width of key i of row. A key w units wide also
// covers the w-1 gaps inside it, as on a real keyboard, so rows of the
// same units end at the same x.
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
	case "meta":
		return kb.MetaActive
	}
	return false
}

// asciiFallback replaces symbols that the label font may lack. Without
// Promptfont, fontGlyph is the label font, and fonts such as Liberation Sans
// or Noto Sans have none of these. "" means draw nothing.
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

// drawable returns s if font has every character in it, else its ASCII
// fallback, so a missing glyph never shows as an empty box.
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
