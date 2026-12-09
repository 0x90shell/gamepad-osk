package main

// Drawing the settings window: title, page tabs, rows as key cells, footer

import "math"

func (r irect) f() FRect {
	return FRect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
}

// printedName is a pad place as the pad prints it ("A", "Cross", "LB"), "Off" for none
func printedName(p ControllerProfile, name string) string {
	if name == "" {
		return "Off"
	}
	if l := p.Labels[name]; l != "" {
		return l
	}
	return buttonText(name)
}

func drawSettings(r *Renderer, l settingsLayout, s *settingsState, snap padSnapshot) {
	t := r.theme
	setColor(r.renderer, t.Bg)
	SDL3RenderClear(r.renderer)

	// Title, and on the right a note or "unsaved changes"
	r.renderText(r.font, "Settings", t.KeyText, l.title.f(), AlignLeft)
	right := s.note
	if right == "" && s.changed() {
		right = "unsaved changes"
	}
	if right != "" {
		r.renderText(r.fontSmall, right, t.ModifierText, l.title.f(), AlignRight)
	}

	// Page tabs: the shown page as an armed modifier
	for i, rc := range l.tabs {
		bg, tc := t.ModifierBg, t.ModifierText
		if i == s.page {
			bg, tc = t.ModifierActiveBg, t.ModifierActiveText
		}
		r.fillBorderedShape(rc.f(), keyRadius(rc.H), bg, t.KeyBorder, 1, false)
		r.renderText(r.fontSmall, pageLabels[i], tc, rc.f(), AlignCenter)
	}

	// Rows as key cells, the focused one in the cursor's colours
	in := 2 * l.pad
	for i, row := range s.pageRows() {
		if i >= len(l.rows) {
			break
		}
		rc := l.rows[i]
		focused := i == s.focus[s.page]
		bg, border, tc := t.KeyBg, t.KeyBorder, t.KeyText
		if focused {
			bg, border, tc = t.HighlightBg, t.HighlightBorder, r.cursorText
		}
		r.fillBorderedShape(rc.f(), keyRadius(rc.H), bg, border, 1, r.keyShadow && !focused)
		label := irect{rc.X + in, rc.Y, l.valueX - in, rc.H}
		r.renderText(r.font, rowLabels[row.key], tc, label.f(), AlignLeft)
		value := valueText(row, &s.cfg)
		if row.page == pageButtons {
			if i := row.get(&s.cfg); i >= 0 {
				value = printedName(snap.profile, row.choices(&s.cfg)[i])
			}
		}
		vr := irect{rc.X + l.valueX, rc.Y, rc.W - l.valueX - in, rc.H}
		r.renderText(r.font, value, tc, vr.f(), AlignRight)
		if s.moved[row.key] {
			mc := t.ModifierText
			if focused {
				mc = tc // readable on the cursor colour
			}
			r.renderText(r.fontSmall, "moved", mc, vr.f(), AlignLeft)
		}
	}

	drawSettingsFooter(r, l.footer, settingsFooter(snap.confirm, snap.back, snap.open, snap.hasWest), snap.profile)
}

// drawSettingsFooter centres the control hints, dropping the last ones
// that do not fit, as the legend does
func drawSettingsFooter(r *Renderer, rc irect, items []footerItem, p ControllerProfile) {
	t := r.theme
	chipH := r.chipHeight()
	gap := float32(r.unit) / 10
	type part struct {
		chip  string
		chipW int32
		text  texCacheEntry
	}
	var parts [][]part
	widths := make([]float32, 0, len(items))
	for _, it := range items {
		var ps []part
		var w float32
		for _, place := range it.places {
			lbl := place
			if !it.keys {
				lbl = printedName(p, place)
			}
			tw, _ := TTF3GetStringSize(r.fontBadge, r.drawable(r.fontBadge, lbl))
			cw, _ := fitBadge(tw, chipH, math.MaxInt32)
			ps = append(ps, part{chip: lbl, chipW: cw})
			w += float32(cw) + gap
		}
		e := r.cachedText(r.fontSmall, it.text, t.ModifierText)
		ps = append(ps, part{text: e})
		w += e.w
		parts = append(parts, ps)
		widths = append(widths, w)
	}
	sep := gap * 6
	total := func(n int) float32 {
		var w float32
		for i := range n {
			w += widths[i]
			if i > 0 {
				w += sep
			}
		}
		return w
	}
	n := len(parts)
	for n > 0 && total(n) > float32(rc.W) {
		n--
	}
	x := float32(rc.X) + (float32(rc.W)-total(n))/2
	mid := float32(rc.Y) + float32(rc.H)/2
	for i, ps := range parts[:n] {
		if i > 0 {
			x += sep
		}
		for _, pt := range ps {
			if pt.chip != "" {
				r.drawChip(KeyBadge{Label: pt.chip}, int32(x), int32(mid)-chipH/2, pt.chipW, t.Bg)
				x += float32(pt.chipW) + gap
				continue
			}
			if pt.text.tex != nil {
				dst := FRect{X: x, Y: mid - pt.text.h/2, W: pt.text.w, H: pt.text.h}
				SDL3RenderTexture(r.renderer, pt.text.tex, nil, &dst)
			}
			x += pt.text.w
		}
	}
}
