package main

// Drawing the settings window: title, page tabs, rows as key cells, footer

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

// drawSettings draws the window but the preview; it returns where an open
// dialog went
func drawSettings(r *Renderer, l settingsLayout, s *settingsState, snap padSnapshot, pv *padTestView) *dialogBoxes {
	t := r.theme
	setColor(r.renderer, t.Bg)
	SDL3RenderClear(r.renderer)

	// Title, and on the right a note or "Unsaved Changes"
	r.renderText(r.font, "Settings", t.KeyText, l.title.f(), AlignLeft)
	if right := s.titleNote(); right != "" {
		r.renderText(r.fontSmall, right, t.ModifierText, l.title.f(), AlignRight)
	}

	// Page tabs: the shown page as an armed modifier
	for i, rc := range l.tabs {
		bg, tc := t.ModifierBg, t.ModifierText
		if i == s.page {
			bg, tc = t.ModifierActiveBg, t.ModifierActiveText
		}
		r.fillBorderedShape(rc.f(), keyRadius(rc.H), bg, t.KeyBorder, 1, false)
		label := fitText(pageLabels[i], rc.W-l.pad, func(s string) int32 {
			w, _ := TTF3GetStringSize(r.fontSmall, s)
			return w
		})
		r.renderText(r.fontSmall, label, tc, rc.f(), AlignCenter)
	}

	// Rows as key cells, the focused one in the cursor's colors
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
		width := func(s string) int32 {
			w, _ := TTF3GetStringSize(r.font, s) // as renderText draws it
			return w
		}
		tagW, _ := TTF3GetStringSize(r.fontSmall, movedTag)
		room := valueRoom(rc.W-2*in, width(rowLabels[row.key]), vr.W, tagW, in, s.moved[row.key] || row.swatch != nil)
		value = fitText(value, room, width)
		r.renderText(r.font, value, tc, vr.f(), AlignRight)
		if s.moved[row.key] {
			mc := t.ModifierText
			if focused {
				mc = tc // readable on the cursor color
			}
			r.renderText(r.fontSmall, movedTag, mc, vr.f(), AlignLeft)
		}
		if row.swatch != nil {
			h := rc.H * 6 / 10
			sw := irect{vr.X, rc.Y + (rc.H-h)/2, h * 2, h}
			r.fillBorderedShape(sw.f(), keyRadius(h), row.swatch(&s.cfg), tc, 1, false)
		}
	}
	if text := s.helpLine(); text != "" {
		r.renderText(r.fontSmall, fitText(text, l.help.W, func(s string) int32 {
			w, _ := TTF3GetStringSize(r.fontSmall, s)
			return w
		}), t.KeyText, l.help.f(), AlignCenter)
	}

	footer := settingsFooter(snap.confirm, snap.back, snap.hasWest, snap.hasNorth && s.pageChanged())
	if s.page == pageTest {
		drawPadTest(r, pv, padTestArea(l), l.u, snap, s.cfg.Gamepad.Deadzone, s.cfg.Gamepad.MouseStick, s.cfg.Theme.KeyHints)
		footer = testFooter(snap.back)
	}
	var boxes *dialogBoxes
	switch {
	case s.noPad: // over an open dialog too: it comes back with the pad
		b := drawBanner(r, l, noPadTitle, s.noPadLines())
		boxes = &b
		footer = noPadFooter()
	case s.popup != nil && s.dialog == nil:
		drawPopup(r, l, s)
		footer = s.popup.footer(snap.confirm, snap.back, len(s.popup.items(&s.cfg)))
	case s.dialog != nil:
		b := drawDialog(r, l, s.dialog)
		boxes = &b
		footer = dialogFooter(snap.confirm, snap.back)
	}
	drawSettingsFooter(r, l.footer, footer, footerBadges(s.cfg, snap.profile))
	return boxes
}

// drawDialog dims the title, tabs and rows, then draws the dialog as a panel
// over the rows; the preview below stays bright
func drawDialog(r *Renderer, l settingsLayout, d *settingsDialog) dialogBoxes {
	t := r.theme
	dimRows(r, l)
	lines := wrapDialogLines(r, r.fontDlgMsg, l, d.lines)
	b := layoutDialog(l, len(lines), len(d.choices))
	r.fillBorderedShape(b.panel.f(), keyRadius(l.u), t.Bg, t.HighlightBorder, 2, r.keyShadow)
	r.renderText(r.fontDlgTitle, d.title, t.KeyText, b.title.f(), AlignCenter)
	for i, rc := range b.lines {
		r.renderText(r.fontDlgMsg, lines[i], t.KeyText, rc.f(), AlignCenter)
	}
	for i, rc := range b.choices {
		bg, border, tc := t.KeyBg, t.KeyBorder, t.KeyText
		if i == d.sel {
			bg, border, tc = t.HighlightBg, t.HighlightBorder, r.cursorText
		}
		r.fillBorderedShape(rc.f(), keyRadius(rc.H), bg, border, 1, r.keyShadow && i != d.sel)
		r.renderText(r.fontDlgBtn, d.choices[i], tc, rc.f(), AlignCenter)
	}
	return b
}

// dimRows dims the window down to the last row
func dimRows(r *Renderer, l settingsLayout) {
	last := l.rows[len(l.rows)-1]
	ow, _ := SDL3GetRenderOutputSize(r.renderer)
	dim := r.theme.Bg
	dim.A = popupDim
	setColor(r.renderer, dim)
	SDL3RenderFillRect(r.renderer, FRect{W: float32(ow), H: float32(last.Y + last.H + l.pad)})
}

// wrapDialogLines wraps the lines to a dialog's or the banner's width
func wrapDialogLines(r *Renderer, font *Font, l settingsLayout, lines []string) []string {
	var out []string
	for _, ln := range lines {
		out = append(out, wrapWords(ln, l.rows[0].W-4*l.pad, func(s string) int32 {
			w, _ := TTF3GetStringSize(font, r.drawable(font, s))
			return w
		})...)
	}
	return capLines(out)
}

// drawBanner covers the rows with a large title and the lines under it
func drawBanner(r *Renderer, l settingsLayout, title string, lines []string) dialogBoxes {
	t := r.theme
	dimRows(r, l)
	lines = wrapDialogLines(r, r.fontDlgTitle, l, lines)
	b := layoutBanner(l, len(lines))
	r.fillBorderedShape(b.panel.f(), keyRadius(l.u), t.Bg, t.HighlightBorder, 2, r.keyShadow)
	r.renderText(r.fontBanner, title, t.KeyText, b.title.f(), AlignCenter)
	for i, rc := range b.lines {
		r.renderText(r.fontDlgTitle, lines[i], t.KeyText, rc.f(), AlignCenter)
	}
	return b
}

// footerBadges gives the pad places' marks as Button Hints has them; with the
// hints off they are names, as the window must say what the buttons do
func footerBadges(cfg Config, p ControllerProfile) func(place string) KeyBadge {
	hints := cfg.Theme.KeyHints
	if hints == "off" {
		hints = "text"
	}
	hints, p = chipStyle(hints, p)
	table := padTable(cfg.Gamepad)
	return func(place string) KeyBadge {
		b := buttonBadge(place, hints, p, table)
		b.Label = printedName(p, place)
		return b
	}
}

// drawSettingsFooter centers the control hints, dropping the last ones
// that do not fit, as the legend does
func drawSettingsFooter(r *Renderer, rc irect, items []footerItem, badge func(place string) KeyBadge) {
	t := r.theme
	chipH := r.chipHeight()
	gap := float32(r.unit) / 10
	keys := r.fonts
	r.fonts = keys.forLegend()
	defer func() { r.fonts = keys }()
	m := r.legendMeasure(r.unit)
	type part struct {
		chip  KeyBadge
		chipW int32
		text  texCacheEntry
		clock bool
		after float32 // space after the part
	}
	var parts [][]part
	widths := make([]float32, 0, len(items))
	for _, it := range items {
		var ps []part
		var w float32
		for i, place := range it.places {
			b := KeyBadge{Label: place}
			if !it.keys {
				b = badge(place)
			}
			cw := m.chip(b)
			after := gap
			if it.arrows && i == len(it.places)-1 {
				after = 0 // "[X]+": the arrows go with the button
			}
			ps = append(ps, part{chip: b, chipW: cw, after: after})
			w += float32(cw) + after
		}
		if it.arrows {
			// X held with the d-pad's left and right, as the accent popup shows them
			plus := r.cachedText(r.fontSmall, "+", t.KeyText)
			arrows := r.cachedText(r.fontSmall, r.drawable(r.fontSmall, "\u25c0\u25b6"), t.KeyText)
			if r.hasPromptfont {
				arrows = r.cachedText(r.fontGlyph, dpadLeftRight, t.KeyText)
			}
			ps = append(ps, part{text: plus}, part{text: arrows, after: gap})
			w += plus.w + arrows.w + gap
		}
		if it.clock {
			ps = append(ps, part{clock: true, after: gap})
			w += float32(chipH) + gap
		}
		e := r.cachedText(r.fontSmall, it.text, t.KeyText)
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
			if pt.chipW > 0 {
				if r.hasPromptfont && pt.chip.Icon != "" {
					r.renderPadIcon(pt.chip.Icon, pt.chip, r.glyphInk,
						FRect{X: x, Y: float32(rc.Y), W: float32(pt.chipW), H: float32(rc.H)}, AlignCenter, float32(rc.H))
				} else {
					r.drawChip(pt.chip, int32(x), int32(mid)-chipH/2, pt.chipW, t.Bg)
				}
				x += float32(pt.chipW) + pt.after
				continue
			}
			if pt.clock {
				r.drawClock(int32(x), int32(mid)-chipH/2, chipH, t.KeyText, 0)
				x += float32(chipH) + pt.after
				continue
			}
			if pt.text.tex != nil {
				dst := FRect{X: x, Y: mid - pt.text.h/2, W: pt.text.w, H: pt.text.h}
				SDL3RenderTexture(r.renderer, pt.text.tex, nil, &dst)
			}
			x += pt.text.w + pt.after
		}
	}
}
