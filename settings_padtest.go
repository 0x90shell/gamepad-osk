package main

// The Pad Test page: the pad's picture with what is held, the sticks and the
// triggers, live. Hold B (mode_hold_ms) or press LB and RB together to go back.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// livePlaces are the places the page lights, in the order the held list names them
var livePlaces = []string{"a", "b", "x", "y", "lb", "rb", "lt", "rt", "l3", "r3",
	"select", "start", "guide", "dpad_up", "dpad_down", "dpad_left", "dpad_right"}

const btnMode = 0x13c // BTN_MODE: the guide button

// padLive is the pad as it is now. Comparable, so the input side sends it
// only when it changes.
type padLive struct {
	held           uint32 // bit i: livePlaces[i]
	lx, ly, rx, ry float64
	lt, rt         float64 // 0 to 1
}

func (p padLive) isHeld(place string) bool {
	for i, n := range livePlaces {
		if n == place {
			return p.held&(1<<i) != 0
		}
	}
	return false
}

// pastDeadzoneBox says whether the mouse stick is out of the dead zone, read
// on each axis alone as setMouse reads it
func pastDeadzoneBox(x, y, dz float64) bool { return math.Abs(x) > dz || math.Abs(y) > dz }

// pastDeadzoneCircle says whether the nav stick is out of the dead zone, a
// circle as navDirs reads it
func pastDeadzoneCircle(x, y, dz float64) bool { return math.Hypot(x, y) > dz }

// navStickPlace is the stick that moves the keyboard's cursor, as setStickAxes picks it
func navStickPlace(mouseStick string) string {
	if mouseStick == "left" {
		return "r3"
	}
	return "l3"
}

// triggerHeld is the pull that lights a trigger, as AnyButtonHeld counts it
const triggerHeld = 0.3

// live reads the pad's state from what the reader has seen: buttons by
// place (after swap_ab and swap_xy), sticks -1 to 1 to two places, triggers
// 0 to 1 (a digital trigger is 0 or 1)
func (gp *GamepadReader) live() padLive {
	var p padLive
	set := func(place string, on bool) {
		for i, n := range livePlaces {
			if n == place && on {
				p.held |= 1 << i
			}
		}
	}
	table := padTable(gp.config.Gamepad)
	for _, place := range []string{"a", "b", "x", "y", "lb", "rb", "l3", "r3", "select", "start"} {
		set(place, gp.btnHeld[table[place].EvdevBtn])
	}
	set("guide", gp.btnHeld[btnMode])
	round := func(v float64) float64 { return math.Round(v*100)/100 + 0 } // + 0: never -0
	norm := func(code uint16) float64 {
		v, ok := gp.axisState[code]
		if !ok {
			return 0 // not read yet: at rest
		}
		return math.Max(-1, math.Min(1, gp.normalizeAxis(code, v)))
	}
	axis := func(code uint16) float64 { return round(norm(code)) }
	p.lx, p.ly = axis(gp.navAxisX), axis(gp.navAxisY)
	p.rx, p.ry = axis(gp.mouseAxisX), axis(gp.mouseAxisY)
	pull := func(code, btn uint16) float64 {
		if gp.btnHeld[btn] {
			return 1
		}
		if _, read := gp.axisState[code]; gp.dinputLayout || !gp.hasAxis[code] || !read {
			return 0 // Z and RZ are the right stick here, or no axis, or not read yet
		}
		return round((norm(code) + 1) / 2)
	}
	p.lt, p.rt = pull(ABS_Z, BTN_TL2), pull(ABS_RZ, BTN_TR2)
	set("lt", p.lt > triggerHeld)
	set("rt", p.rt > triggerHeld)
	hx, hy := gp.axisState[ABS_HAT0X], gp.axisState[ABS_HAT0Y]
	set("dpad_up", hy < 0 || gp.btnHeld[BTN_DPAD_UP])
	set("dpad_down", hy > 0 || gp.btnHeld[BTN_DPAD_DOWN])
	set("dpad_left", hx < 0 || gp.btnHeld[BTN_DPAD_LEFT])
	set("dpad_right", hx > 0 || gp.btnHeld[BTN_DPAD_RIGHT])
	return p
}

// When a mode hold's hint shows: the Pad Test's leave hold and the close
// button's switch to mouse mode. The hold itself is mode_hold_ms.
const holdHintAfter = 500 * time.Millisecond

// padTest decides when the page is left: the back place held for leaveHold
// (mode_hold_ms), or LB and RB down together. Pure: the clock is passed in.
type padTest struct {
	back, lb, rb uint16
	held         map[uint16]bool
	backSince    time.Time // zero: back is up
	leaveHold    time.Duration
}

func newPadTest(g GamepadConfig, back string) *padTest {
	table := padTable(g)
	return &padTest{back: table[back].EvdevBtn, lb: table["lb"].EvdevBtn, rb: table["rb"].EvdevBtn,
		held: map[uint16]bool{}, leaveHold: time.Duration(g.ModeHoldMs) * time.Millisecond}
}

// button takes one raw button event; true: leave now (LB and RB both down)
func (t *padTest) button(code uint16, pressed bool, now time.Time) bool {
	t.held[code] = pressed
	if code == t.back {
		if !pressed {
			t.backSince = time.Time{}
		} else if t.backSince.IsZero() {
			t.backSince = now
		}
	}
	return pressed && (code == t.lb || code == t.rb) && t.held[t.lb] && t.held[t.rb]
}

// tick says whether the back hold has run out, whether its hint shows, and
// when tick next has something to do (zero: nothing until a button)
func (t *padTest) tick(now time.Time) (leave, hint bool, next time.Time) {
	if t.backSince.IsZero() {
		return false, false, time.Time{}
	}
	d := now.Sub(t.backSince)
	if d >= t.leaveHold {
		return true, false, time.Time{}
	}
	if d >= holdHintAfter {
		return false, true, t.backSince.Add(t.leaveHold)
	}
	return false, false, t.backSince.Add(holdHintAfter)
}

// reset forgets every held button, as after a leave or a focus loss
func (t *padTest) reset() {
	if t == nil {
		return
	}
	clear(t.held)
	t.backSince = time.Time{}
}

// testFooter is the page's control hints; leaveMs is the back hold
func testFooter(back string, pad bool, leaveMs int) []footerItem {
	if !pad {
		return []footerItem{{places: []string{"Esc"}, text: "Back", keys: true}, {places: []string{"Tab"}, text: "Page", keys: true}}
	}
	return []footerItem{{places: []string{back}, text: "Hold " + holdSecs(leaveMs) + " s: Back"}, {places: []string{"lb", "rb"}, text: "Back"}}
}

// holdSecs is a hold in seconds, with one decimal only when it needs one: 2, 2.5
func holdSecs(ms int) string {
	return strconv.FormatFloat(math.Round(float64(ms)/100)/10, 'f', -1, 64)
}

// testHintText is shown while the back place is held, before the leave
func testHintText(p ControllerProfile, back string) string {
	return "Keep Holding " + printedName(p, back) + ": Leave the Test"
}

// testLines are the text lines under the picture, as words: each is drawn
// and cached alone, so a moving stick makes a bounded set of textures. ""
// is a wider gap.
func testLines(p ControllerProfile, live padLive) [3][]string {
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	pct := func(v float64) string { return strconv.Itoa(int(math.Round(v*100))) + " %" }
	held := []string{"Held:"}
	for _, place := range livePlaces {
		if live.isHeld(place) {
			held = append(held, testPlaceName(p, place))
		}
	}
	if len(held) == 1 {
		held = []string{"Nothing Held"}
	}
	return [3][]string{
		{"Left Stick", num(live.lx), num(live.ly), "", "Right Stick", num(live.rx), num(live.ry)},
		{printedName(p, "lt"), pct(live.lt), "", printedName(p, "rt"), pct(live.rt)},
		held,
	}
}

// drawWords draws words centered in rc, a space apart, "" as a wider gap.
// Words that do not fit are left off the end and counted ("+3").
func (r *Renderer) drawWords(font *Font, words []string, col Color, rc irect) {
	space := float32(r.unit) / 5
	entry := func(s string) texCacheEntry {
		if s == "" {
			return texCacheEntry{}
		}
		return r.cachedText(font, r.drawable(font, s), col)
	}
	width := func(ws []string) float32 {
		var w float32
		for i, s := range ws {
			w += entry(s).w
			if i > 0 {
				w += space
			}
			if s == "" {
				w += space
			}
		}
		return w
	}
	shown := words
	for n := len(words) - 1; width(shown) > float32(rc.W) && n > 1; n-- {
		shown = append(words[:n:n], "+"+strconv.Itoa(len(words)-n)) //nolint:gocritic // the full slice makes append copy
	}
	x := float32(rc.X) + (float32(rc.W)-width(shown))/2
	for i, s := range shown {
		if i > 0 {
			x += space
		}
		if s == "" {
			x += space
			continue
		}
		e := entry(s)
		if e.tex != nil {
			SDL3RenderTexture(r.renderer, e.tex, nil, &FRect{X: x, Y: float32(rc.Y) + (float32(rc.H)-e.h)/2, W: e.w, H: e.h})
		}
		x += e.w
	}
}

// testPlaceName names a place for the held list
func testPlaceName(p ControllerProfile, place string) string {
	switch place {
	case "dpad_up":
		return "Up"
	case "dpad_down":
		return "Down"
	case "dpad_left":
		return "Left"
	case "dpad_right":
		return "Right"
	}
	return printedName(p, place)
}

// heldNames lists the held places, for the log
func heldNames(p padLive) string {
	var out []string
	for _, n := range livePlaces {
		if p.isHeld(n) {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

// padTestArea is the page's room: from the first row to the footer
func padTestArea(l settingsLayout) irect {
	first := l.rows[0]
	return irect{first.X, first.Y, first.W, l.footer.Y - l.pad - first.Y}
}

// padTestLayout places the page in the area between the tabs and the footer
type padTestLayout struct {
	header        irect
	ox, oy, scale float64 // the picture's design space: top left and scale
	picW, picH    int32
	lines         [3]irect
	hint          irect
}

func layoutPadTest(area irect, u int32) padTestLayout {
	var l padTestLayout
	lineH := u * 3 / 4
	l.header = irect{area.X, area.Y, area.W, u}
	l.hint = irect{area.X, area.Y + area.H - u, area.W, u}
	top := area.Y + u + u/2
	room := l.hint.Y - u/2 - 3*lineH - u/2 - top // the picture's height at most
	l.scale = math.Max(0.5, math.Min(float64(area.W)*0.9/outlineW, float64(room)/outlineH))
	l.picW, l.picH = int32(math.Ceil(outlineW*l.scale)), int32(math.Ceil(outlineH*l.scale))
	l.ox = float64(area.X) + float64(area.W-l.picW)/2
	l.oy = float64(top)
	y := top + l.picH + u/2
	for i := range l.lines {
		l.lines[i] = irect{area.X, y, area.W, lineH}
		y += lineH
	}
	return l
}

// at maps a design-space box to the window
func (l padTestLayout) at(x, y, w, h float64) FRect {
	return FRect{X: float32(l.ox + x*l.scale), Y: float32(l.oy + y*l.scale), W: float32(w * l.scale), H: float32(h * l.scale)}
}

// padTestView keeps the body's picture between frames
type padTestView struct {
	tex *Texture
	key string
}

func (v *padTestView) release() {
	SDL3DestroyTexture(v.tex)
	v.tex = nil
	v.key = ""
}

// body returns the outline's texture at the layout's size, made again when
// the outline, size or color changes
func (v *padTestView) body(r *Renderer, o padOutline, l padTestLayout, col Color) *Texture {
	key := fmt.Sprint(o, l.picW, l.picH, col)
	if key == v.key && v.tex != nil {
		return v.tex
	}
	v.release()
	lines := parsePath(outlineSpecs[o].body, outlineSteps(l.scale))
	px := strokeRGBA(lines, l.scale, math.Max(1.5, outlineStroke*l.scale), l.picW, l.picH, col)
	v.tex = SDL3CreateTextureRGBA(r.renderer, l.picW, l.picH, px)
	v.key = key
	return v.tex
}

// fillRound draws a bordered circle or pill whatever the key style
func (r *Renderer) fillRound(rect FRect, bg, border Color) {
	s := shapeSpec{W: int32(rect.W), H: int32(rect.H), Radius: min(rect.W, rect.H) / 2, Bg: bg,
		Border: border, BorderW: 1, Bordered: true}
	r.drawShape(rect.X, rect.Y, s)
}

// drawPadTest draws the page in area. deadzone and mouseStick are the
// keyboard's: the page shows how the keyboard reads each stick.
func drawPadTest(r *Renderer, v *padTestView, area irect, u int32, snap padSnapshot, deadzone float64, mouseStick, hints string) {
	t := r.theme
	l := layoutPadTest(area, u)
	p := snap.profile
	head := "No Gamepad"
	if snap.open {
		head = p.Name + ": Press Buttons, Move Sticks"
	}
	r.renderText(r.fontSmall, head, t.ModifierText, l.header.f(), AlignCenter)
	o := outlineFor(p.ID)
	if tex := v.body(r, o, l, t.ModifierText); tex != nil {
		dst := FRect{X: float32(l.ox), Y: float32(l.oy), W: float32(l.picW), H: float32(l.picH)}
		SDL3RenderTexture(r.renderer, tex, nil, &dst)
	}
	live := snap.live
	s := outlineSpecs[o]
	for _, c := range padControls(o) {
		rc := l.at(c.X, c.Y, c.W, c.H)
		on := live.isHeld(c.place)
		bg := t.KeyBg
		if on {
			bg = t.HighlightBg
			if bc, ok := p.Colors[c.place]; ok {
				bg = bc // a lit face button in its print's color
			}
		}
		switch {
		case c.place == "lt" || c.place == "rt":
			r.fillRound(rc, t.KeyBg, t.KeyBorder)
			pull := live.lt
			if c.place == "rt" {
				pull = live.rt
			}
			if pull > 0 {
				// a plain rect: a shape per width would flood the shape cache
				in := float32(max(1, u/20))
				f := FRect{X: rc.X + rc.H/2, Y: rc.Y + in, W: (rc.W - rc.H) * float32(pull), H: rc.H - 2*in}
				setColor(r.renderer, t.HighlightBg)
				SDL3RenderFillRect(r.renderer, f)
			}
		case c.place == "l3" || c.place == "r3":
			r.fillRound(rc, t.KeyBg, t.KeyBorder)
			x, y, nav := live.lx, live.ly, c.place == navStickPlace(mouseStick)
			if c.place == "r3" {
				x, y = live.rx, live.ry
			}
			ctr := c.center()
			dot, travel := 2.5, s.stickR-5 // small: the dead zone shows around it at rest
			dz := deadzone * travel
			if nav && dz > 0 {
				// a circle: the nav stick counts past dz in any direction
				r.fillRound(l.at(ctr.X-dz, ctr.Y-dz, 2*dz, 2*dz), t.KeyBg, t.ModifierText)
			}
			dc := t.ModifierText
			if on || nav && pastDeadzoneCircle(x, y, deadzone) || !nav && pastDeadzoneBox(x, y, deadzone) {
				dc = t.HighlightBg
			}
			if m := math.Hypot(x, y); m > 1 {
				x, y = x/m, y/m // a diagonal stays on the base
			}
			r.fillRound(l.at(ctr.X+x*travel-dot, ctr.Y+y*travel-dot, 2*dot, 2*dot), dc, dc)
			if !nav && dz > 0 {
				// a square: the mouse reads the dead zone on each axis alone
				box := l.at(ctr.X-dz, ctr.Y-dz, 2*dz, 2*dz)
				setColor(r.renderer, t.ModifierText)
				for _, e := range []FRect{{X: box.X, Y: box.Y, W: box.W, H: 1}, {X: box.X, Y: box.Y + box.H - 1, W: box.W, H: 1},
					{X: box.X, Y: box.Y, W: 1, H: box.H}, {X: box.X + box.W - 1, Y: box.Y, W: 1, H: box.H}} {
					SDL3RenderFillRect(r.renderer, e) // an outline: the shape cache fills its border
				}
			}
		case c.shape == shapeBar:
			r.fillRound(rc, bg, t.KeyBorder)
		case c.shape == shapeRect:
			r.fillBorderedShape(rc, rc.H/4, bg, t.KeyBorder, 1, false)
		default:
			r.fillRound(rc, bg, t.KeyBorder)
			if c.place == "a" || c.place == "b" || c.place == "x" || c.place == "y" {
				fill, ring := r.testFaceInk(testFaceColor(p, c.place, hints), on, bg)
				r.renderRingedText(r.fontBadge, r.drawable(r.fontBadge, printedName(p, c.place)), fill, ring, rc, AlignCenter)
			}
		}
	}
	for i, words := range testLines(p, live) {
		r.drawWords(r.fontSmall, words, t.KeyText, l.lines[i])
	}
	if snap.testHint {
		r.renderText(r.fontSmall, r.drawable(r.fontSmall, testHintText(p, snap.back)), t.KeyText, l.hint.f(), AlignCenter)
	}
}

// testFaceInk is a face button letter's fill and ring on the Pad Test page: as a key's icon (a brand
// color ringed in the theme's black or white), or the cursor's label color with no ring while held
func (r *Renderer) testFaceInk(face Color, on bool, bg Color) (fill, ring Color) {
	if on {
		return readableText(r.cursorText, bg), Color{}
	}
	return padIconColors(KeyBadge{Color: face}, r.glyphInk, r.padRing)
}

// testFaceColor is a face button letter's brand color on the Pad Test page: as on the keys, only
// with key_hints = pad_color (zero otherwise: the letter takes the glyph color)
func testFaceColor(p ControllerProfile, place, hints string) Color {
	if hints != "pad_color" {
		return Color{}
	}
	return p.Colors[place]
}
