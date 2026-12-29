package main

// Settings window layout: where the title, tabs, rows and footer go. No SDL.

import (
	"strconv"
	"strings"
)

type irect struct{ X, Y, W, H int32 }

func (r irect) contains(o irect) bool {
	return o.X >= r.X && o.Y >= r.Y && o.X+o.W <= r.X+r.W && o.Y+o.H <= r.Y+r.H
}

func (r irect) overlaps(o irect) bool {
	return r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H
}

// settingsMaxRows is the longest page
const settingsMaxRows = 11

// settingsUnits is the window height in row units: title, tabs, the rows, the help line,
// the preview and the footer; settingsPads the gaps between them
const (
	settingsPreviewUnits = 7 // the keyboard as wide as the rows
	settingsUnits        = 1 + 1 + settingsMaxRows + 1 + settingsPreviewUnits + 1
	settingsPads         = 2 + 1 + 1 + settingsMaxRows + 1 + 1
)

// settingsMaxCols caps the content width in row units
const settingsMaxCols = 20

func settingsPad(u int32) int32 { return max32(4, u/10) }

// settingsSize picks the row unit and window size from the display's usable
// area: 95 % of its height, to read from a couch, and no wider than 90 % of it
func settingsSize(usableW, usableH int32) (u, w, h int32) {
	h = usableH * 19 / 20
	u = min(max((h*10)/(settingsUnits*10+settingsPads), 18), 200)
	for u > 18 && settingsUnits*u+settingsPads*settingsPad(u) > h {
		u-- // the smallest pads are more than a tenth of a row
	}
	pad := settingsPad(u)
	h = settingsUnits*u + settingsPads*pad
	w = min(16*u+2*pad, usableW*9/10)
	return u, w, h
}

// settingsFontUnit is the key size whose text the window uses: larger than its rows, so its
// smallest text is about the keyboard legend's on the same screen
func settingsFontUnit(u int32) int32 { return u * 7 / 5 }

type settingsLayout struct {
	u, pad  int32
	help    irect // the line about the focused row
	title   irect
	tabs    []irect
	rows    []irect // settingsMaxRows of them; a page uses the first ones
	valueX  int32   // where a row's value starts, from the row's left
	preview irect
	footer  irect
}

// layoutSettings places everything in a w x h window at row unit u
func layoutSettings(w, h, u int32, tabs int) settingsLayout {
	pad := settingsPad(u)
	l := settingsLayout{u: u, pad: pad}
	// a column no wider than settingsMaxCols units, centered: in case a
	// compositor makes the fixed window bigger anyway
	inner := min(w-4*pad, settingsMaxCols*u)
	x := (w - inner) / 2
	y := 2 * pad
	l.title = irect{x, y, inner, u}
	y += u + pad
	tw := (inner - int32(tabs-1)*pad) / int32(tabs) //nolint:gosec // G115: a few tabs
	for i := range tabs {
		l.tabs = append(l.tabs, irect{x + int32(i)*(tw+pad), y, tw, u}) //nolint:gosec // G115: a few tabs
	}
	y += u + pad
	for range settingsMaxRows {
		l.rows = append(l.rows, irect{x, y, inner, u})
		y += u + pad
	}
	l.valueX = inner * 11 / 20
	l.help = irect{x, y, inner, u}
	y += u + pad
	l.footer = irect{x, h - 2*pad - u, inner, u}
	l.preview = irect{x, y, inner, l.footer.Y - pad - y}
	return l
}

// dialogMaxLines is how many text lines a dialog shows over the rows
const dialogMaxLines = settingsMaxRows - 3

// dialogLineH is the height of one dialog text line: closer than the rows
func dialogLineH(u int32) int32 { return u * 3 / 5 }

// dialogFontPts are the dialog's title, message and choice sizes: larger
// than the rows' text, the choices a little larger than the message. The last
// is the banner's title
func dialogFontPts(u int32) [4]int32 {
	pt := func(pct, least int32) int32 { return max32(least, (u*pct+50)/100) }
	return [4]int32{pt(62, 14), pt(50, 11), pt(56, 12), pt(110, 24)}
}

// capLines keeps the lines that fit; the last one then says how many are left out
func capLines(lines []string) []string {
	if len(lines) <= dialogMaxLines {
		return lines
	}
	return append(lines[:dialogMaxLines-1:dialogMaxLines-1], "+"+strconv.Itoa(len(lines)-dialogMaxLines+1)+" More")
}

type dialogBoxes struct {
	panel, title irect
	lines        []irect // as many as fit, at most dialogMaxLines
	choices      []irect
}

// layoutDialog centers a dialog panel over the rows: the title, the lines,
// then the choices as a centered row of cells
func layoutDialog(l settingsLayout, lines, choices int) dialogBoxes {
	u, pad := l.u, l.pad
	n := int32(min(lines, dialogMaxLines)) //nolint:gosec // G115: a few lines
	in := 2 * pad
	lh := dialogLineH(u)
	first, last := l.rows[0], l.rows[len(l.rows)-1]
	h := 2*u + pad + 2*in
	if n > 0 {
		h += n*lh + pad
	}
	b := dialogBoxes{panel: irect{first.X, first.Y + (last.Y+last.H-first.Y-h)/2, first.W, h}}
	y := b.panel.Y + in
	b.title = irect{b.panel.X + in, y, b.panel.W - 2*in, u}
	y += u + pad
	for range n {
		b.lines = append(b.lines, irect{b.panel.X + in, y, b.panel.W - 2*in, lh})
		y += lh
	}
	if n > 0 {
		y += pad
	}
	k := int32(choices) //nolint:gosec // G115: a few choices
	cw := min(5*u, (b.panel.W-2*in-(k-1)*pad)/max(k, 1))
	x := b.panel.X + (b.panel.W-(k*cw+(k-1)*pad))/2
	for i := range k {
		b.choices = append(b.choices, irect{x + i*(cw+pad), y, cw, u})
	}
	return b
}

// layoutBanner lays a panel over all the rows, a tall title and the lines
// centered in it
func layoutBanner(l settingsLayout, lines int) dialogBoxes {
	u, in := l.u, 2*l.pad
	n := int32(min(lines, dialogMaxLines)) //nolint:gosec // G115: a few lines
	first, last := l.rows[0], l.rows[len(l.rows)-1]
	b := dialogBoxes{panel: irect{first.X, first.Y, first.W, last.Y + last.H - first.Y}}
	y := b.panel.Y + (b.panel.H-(2*u+n*u))/2
	b.title = irect{first.X + in, y, first.W - 2*in, 2 * u}
	y += 2 * u
	for range n {
		b.lines = append(b.lines, irect{first.X + in, y, first.W - 2*in, u})
		y += u
	}
	return b
}

// wrapWords breaks text into lines no wider than maxW, by words; a word
// wider than a line gets a line of its own, cut to fit
func wrapWords(text string, maxW int32, width func(string) int32) []string {
	var out []string
	line := ""
	for w := range strings.FieldsSeq(text) {
		w = fitText(w, maxW, width)
		try := w
		if line != "" {
			try = line + " " + w
		}
		if line != "" && width(try) > maxW {
			out = append(out, line)
			try = w
		}
		line = try
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// fitText is text cut to maxW with an ellipsis; one rune and the ellipsis
// when nothing shorter fits
func fitText(text string, maxW int32, width func(string) int32) string {
	for r := []rune(text); width(text) > maxW && len(r) > 1; {
		r = r[:len(r)-1]
		text = string(r) + "\u2026"
	}
	return text
}

// valueRoom is how wide a row's value may draw, right-aligned: up to the
// label and a gap, and with the Moved tag at the value area's left, up to
// the tag and a gap too
func valueRoom(inner, labelW, valueW, tagW, gap int32, moved bool) int32 {
	room := inner - labelW - gap
	if moved {
		room = min(room, valueW-tagW-gap)
	}
	return room
}
