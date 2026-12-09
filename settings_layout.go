package main

// Settings window layout: where the title, tabs, rows and footer go. No SDL.

type irect struct{ X, Y, W, H int32 }

func (r irect) contains(o irect) bool {
	return o.X >= r.X && o.Y >= r.Y && o.X+o.W <= r.X+r.W && o.Y+o.H <= r.Y+r.H
}

func (r irect) overlaps(o irect) bool {
	return r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H
}

// settingsMaxRows is the longest page
const settingsMaxRows = 10

// settingsUnits is the window height in row units: title, tabs, the rows,
// the preview (3c2) and the footer; settingsPads the gaps between them
const (
	settingsPreviewUnits = 4
	settingsUnits        = 1 + 1 + settingsMaxRows + settingsPreviewUnits + 1
	settingsPads         = 2 + 1 + 1 + settingsMaxRows + 1
)

// settingsMaxCols caps the content width in row units
const settingsMaxCols = 20

func settingsPad(u int32) int32 { return max32(4, u/10) }

// settingsSize picks the row unit and window size from the display's usable
// area: 60 % of its height, width to fit, no wider than 90 % of it
func settingsSize(usableW, usableH int32) (u, w, h int32) {
	h = usableH * 6 / 10
	u = (h - settingsPads*4) / settingsUnits
	u = min(max(u, 22), 72)
	pad := settingsPad(u)
	h = settingsUnits*u + settingsPads*pad
	w = min(16*u+2*pad, usableW*9/10)
	return u, w, h
}

type settingsLayout struct {
	u, pad  int32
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
	// a column no wider than settingsMaxCols units, centred: a tiling
	// compositor may give the window the whole screen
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
	l.footer = irect{x, h - 2*pad - u, inner, u}
	l.preview = irect{x, y, inner, l.footer.Y - pad - y}
	return l
}
