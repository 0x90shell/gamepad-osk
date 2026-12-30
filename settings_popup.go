package main

// The settings window's popups: a list of a row's choices and a grid of colors.
// What is under the cursor shows in the preview at once; Back puts the old value back.

import (
	"maps"
	"slices"
	"strconv"
)

// settingsPopup covers the rows while open, and every input goes to it
type settingsPopup struct {
	row settingsRow // the row it is for
	sel int
	// grid: the colors, gridCols a line; nil for a list
	colors []Color
	moved  bool                   // the cursor has left where it opened
	undo   func(s *settingsState) // the state before it opened
}

// popupVisible is how many list items show at once: every row but the title's
const popupVisible = settingsMaxRows - 1

// The grid: white to black, then twelve hues from light to dark
const (
	gridCols = 13
	gridRows = 7
)

var gridColors = func() []Color {
	var out []Color
	for y, l := range [gridRows]int{92, 80, 68, 55, 42, 28, 12} {
		out = append(out, fromHSL([3]int{0, 0, [gridRows]int{100, 83, 67, 50, 33, 17, 0}[y]}))
		for h := range gridCols - 1 {
			out = append(out, fromHSL([3]int{h * 30, 75, l}))
		}
	}
	return out
}()

// nearestColor is the index of the color closest to c
func nearestColor(colors []Color, c Color) int {
	best, at := -1, 0
	for i, g := range colors {
		dr, dg, db := int(g.R)-int(c.R), int(g.G)-int(c.G), int(g.B)-int(c.B)
		if d := dr*dr + dg*dg + db*db; best < 0 || d < best {
			best, at = d, i
		}
	}
	return at
}

// snapshot keeps the config, the themes and the Colors page as they are, for undo
func (s *settingsState) snapshot() func(*settingsState) {
	// Themes too: a deleted theme stays there until Save, and a new one may have taken its name
	cfg, custom, themes, ed := s.cfg, maps.Clone(customThemes), maps.Clone(Themes), *s.colors
	return func(s *settingsState) {
		clear(customThemes)
		maps.Copy(customThemes, custom)
		clear(Themes)
		maps.Copy(Themes, themes)
		sortThemes()
		s.cfg, *s.colors = cfg, ed
	}
}

// openList shows the choices of a row
func (s *settingsState) openList(row settingsRow) {
	s.popup = &settingsPopup{row: row, sel: max(0, row.get(&s.cfg)), undo: s.snapshot()}
}

// openGrid shows the colors for the chosen part, on the one nearest to its own
func (s *settingsState) openGrid(row settingsRow) {
	if s.colors.full(&s.cfg) {
		return // the line under the rows says why
	}
	s.popup = &settingsPopup{row: row, colors: gridColors, undo: s.snapshot(),
		sel: nearestColor(gridColors, themeParts[s.colors.part].get(GetTheme(s.cfg.Theme.Name)))}
}

func (s *settingsState) closePopup(keep bool) {
	if s.popup != nil && !keep {
		s.popup.undo(s)
	}
	s.popup = nil
}

// popupInput moves in the popup, takes what is under the cursor or goes back
func (s *settingsState) popupInput(in settingsInput) {
	p := s.popup
	switch in.ctl {
	case ctlConfirm:
		// the grid opens on the nearest color, not the part's own: with no move the part keeps its color
		if p.colors != nil && p.moved {
			s.colors.pickColor(&s.cfg, p.colors[p.sel])
		}
		s.closePopup(true)
		s.note = ""
		return
	case ctlBack:
		s.closePopup(false)
		return
	case ctlPrevPage, ctlNextPage: // a screenful of a long list
		if p.colors == nil {
			dir := map[bool]int{true: 1, false: -1}[in.ctl == ctlNextPage]
			s.popupMove(min(max(p.sel+dir*popupVisible, 0), len(p.row.choices(&s.cfg))-1))
		}
	case ctlNone:
		if p.colors != nil {
			x, y := p.sel%gridCols, p.sel/gridCols
			x = (x + in.dx + gridCols) % gridCols // the hues are a circle
			y = min(max(y+in.dy, 0), len(p.colors)/gridCols-1)
			s.popupMove(y*gridCols + x)
			return
		}
		n := len(p.row.choices(&s.cfg))
		s.popupMove(stepRow(p.sel, in.dy, n, in.held))
	case ctlSave, ctlRevert, ctlLeaveTest:
	}
}

// popupMove puts the cursor on an item and shows it in the preview
func (s *settingsState) popupMove(sel int) {
	p := s.popup
	if sel == p.sel {
		return
	}
	p.sel, p.moved = sel, true
	if p.colors != nil {
		s.colors.pickColor(&s.cfg, p.colors[sel])
		return
	}
	p.row.set(&s.cfg, sel)
}

// pickColor gives the chosen part a color, as the sliders do
func (e *themeEditor) pickColor(c *Config, col Color) {
	if e.full(c) || e.sliders(c) == toHSL(col) && e.color == col {
		return
	}
	e.color, e.hsl = col, toHSL(col)
	e.setColor(c, col)
}

// items are a list's choices
func (p *settingsPopup) items(c *Config) []string {
	if p.colors != nil {
		return nil
	}
	return p.row.choices(c)
}

// popupTop is the first list item shown: the cursor's stays in the middle but at the ends
func popupTop(sel, n int) int { return max(0, min(sel-popupVisible/2, n-popupVisible)) }

// popupFooter is the popup's control hints
func (p *settingsPopup) footer(confirm, back string, n int) []footerItem {
	items := []footerItem{{places: []string{confirm}, text: dialogPickText}, {places: []string{back}, text: dialogBackText}}
	if p.colors == nil && n > popupVisible {
		items = append(items, footerItem{places: []string{"lb", "rb"}, text: "Page"})
	}
	return items
}

// drawPopup covers the rows with the list or the grid
func drawPopup(r *Renderer, l settingsLayout, s *settingsState) {
	t, p := r.theme, s.popup
	first, last := l.rows[0], l.rows[len(l.rows)-1]
	panel := irect{first.X, first.Y, first.W, last.Y + last.H + l.pad/2 - first.Y}
	dimRows(r, l)
	r.fillBorderedShape(panel.f(), keyRadius(l.u), t.Bg, t.HighlightBorder, 2, r.keyShadow)
	in := 2 * l.pad
	head := irect{first.X + in, first.Y, first.W - 2*in, first.H}
	if p.colors != nil {
		r.renderText(r.font, themeTitle(themeParts[s.colors.part].key), t.KeyText, head.f(), AlignLeft)
		r.renderText(r.fontSmall, hexColor(p.colors[p.sel]), t.KeyText, head.f(), AlignRight)
		drawGrid(r, l, p)
		return
	}
	names := p.row.choices(&s.cfg)
	r.renderText(r.font, rowLabels[p.row.key], t.KeyText, head.f(), AlignLeft)
	r.renderText(r.fontSmall, strconv.Itoa(p.sel+1)+" of "+strconv.Itoa(len(names)), t.KeyText, head.f(), AlignRight)
	top := popupTop(p.sel, len(names))
	for i := top; i < min(len(names), top+popupVisible); i++ {
		slot := l.rows[i-top+1]
		rc := irect{slot.X + in, slot.Y, slot.W - 2*in, slot.H - l.pad/2}
		bg, border, tc := t.KeyBg, t.KeyBorder, t.KeyText
		if i == p.sel {
			bg, border, tc = t.HighlightBg, t.HighlightBorder, r.cursorText
		}
		r.fillBorderedShape(rc.f(), keyRadius(rc.H), bg, border, 1, false)
		sw := p.row.swatches(&s.cfg, i)
		h := rc.H * 6 / 10
		x := rc.X + rc.W - in
		for _, c := range slices.Backward(sw) {
			x -= h * 3 / 2
			r.fillBorderedShape(irect{x, rc.Y + (rc.H-h)/2, h * 3 / 2, h}.f(), keyRadius(h), c, tc, 1, false)
			x -= l.pad
		}
		room := x - rc.X - in
		text := fitText(choiceText(p.row.key, p.row.page, names[i]), room, func(s string) int32 {
			w, _ := TTF3GetStringSize(r.font, s)
			return w
		})
		r.renderText(r.font, text, tc, irect{rc.X + in, rc.Y, room, rc.H}.f(), AlignLeft)
	}
}

// gridCell is where color i of the grid goes: the grid fills the rows under the title
func gridCell(l settingsLayout, i int) irect {
	in := 2 * l.pad
	first, last := l.rows[1], l.rows[len(l.rows)-1]
	w, h := first.W-2*in, last.Y+last.H-in-first.Y
	x, y := int32(i%gridCols), int32(i/gridCols) //nolint:gosec // G115: a small grid
	x0, x1 := w*x/gridCols, w*(x+1)/gridCols
	y0, y1 := h*y/gridRows, h*(y+1)/gridRows
	return irect{first.X + in + x0, first.Y + y0, x1 - x0, y1 - y0}
}

func drawGrid(r *Renderer, l settingsLayout, p *settingsPopup) {
	gap := max32(1, l.pad/4)
	for i, c := range p.colors {
		rc := gridCell(l, i)
		setColor(r.renderer, c)
		SDL3RenderFillRect(r.renderer, irect{rc.X + gap, rc.Y + gap, rc.W - 2*gap, rc.H - 2*gap}.f())
		setColor(r.renderer, r.theme.ModifierText) // black must not melt into a dark window, nor white into a light one
		SDL3RenderRect(r.renderer, irect{rc.X + gap, rc.Y + gap, rc.W - 2*gap, rc.H - 2*gap}.f())
	}
	// the cursor: a frame that reads on any color, light with a dark line on both sides
	rc := gridCell(l, p.sel)
	w := max32(2, l.pad/2)
	for i := -w; i <= w; i++ {
		col := Color{0xff, 0xff, 0xff, 0xff}
		if i < -w/2 || i > w/2 {
			col = Color{0, 0, 0, 0xff}
		}
		setColor(r.renderer, col)
		SDL3RenderRect(r.renderer, irect{rc.X + gap - i, rc.Y + gap - i, rc.W - 2*gap + 2*i, rc.H - 2*gap + 2*i}.f())
	}
}
