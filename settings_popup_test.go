package main

import (
	"maps"
	"slices"
	"testing"
)

func (s *settingsState) press(c settingsControl) { s.apply(settingsInput{ctl: c}) }
func (s *settingsState) move(dx, dy int)         { s.apply(settingsInput{dx: dx, dy: dy}) }
func popupState(t *testing.T, key string) *settingsState {
	t.Helper()
	s, _ := colorsState(t)
	focusRow(t, s, key)
	s.press(ctlConfirm)
	if s.popup == nil {
		t.Fatalf("confirm on %s opened no popup", key)
	}
	return s
}

// Every row has a help line that fits its place with real fonts, on the smallest and the largest window
func TestRowHelp(t *testing.T) {
	noCustomThemes(t)
	s := newSettingsState(DefaultConfig())
	for _, sz := range [][2]int32{{1280, 720}, {1920, 1080}, {3840, 2160}} {
		u, w, h := settingsSize(sz[0], sz[1])
		l, f := layoutSettings(w, h, u, len(pageLabels)), openTestFonts(t, settingsFontUnit(u))
		for _, r := range s.rows {
			help := rowHelp[r.key]
			if tw, _ := TTF3GetStringSize(f.fontSmall, help); help == "" || tw > l.help.W {
				t.Errorf("%v %s: help %q is %d px wide, room %d", sz, r.key, help, tw, l.help.W)
			}
		}
		for i, label := range pageLabels {
			if tw, _ := TTF3GetStringSize(f.fontSmall, label); tw > l.tabs[i].W-l.pad {
				t.Errorf("%v: tab %q is %d px wide, room %d", sz, label, tw, l.tabs[i].W-l.pad)
			}
		}
	}
	for key := range rowHelp {
		if !slices.ContainsFunc(s.rows, func(r settingsRow) bool { return r.key == key }) {
			t.Errorf("help for %q, which is no row", key)
		}
	}
	focusRow(t, s, "scale")
	if got := s.helpLine(); got != rowHelp["scale"] {
		t.Errorf("help line %q, want the focused row's", got)
	}
	s.page = pageTest
	if got := s.helpLine(); got != "" {
		t.Errorf("Pad Test: help line %q", got)
	}
}

// A warning about the theme takes the help line's place
func TestHelpLineWarning(t *testing.T) {
	s, _ := colorsState(t)
	setCustomTheme("custom_1", customTheme{base: "nord", parts: map[string]Color{"text": GetTheme("nord").KeyBg}})
	sortThemes()
	s.cfg.Theme.Name = "custom_1"
	if warn := s.colors.warning(&s.cfg); warn == "" || s.helpLine() != warn {
		t.Errorf("help line %q, want the warning %q", s.helpLine(), warn)
	}
}

// The list opens on the current choice, shows each one at once, takes it on confirm and puts the old one
// back on Back; left and right on the row still step
func TestListPopup(t *testing.T) {
	s := popupState(t, "theme")
	was := s.cfg.Theme.Name
	n := len(themeOrder)
	if themeOrder[s.popup.sel] != was {
		t.Errorf("opens on %q, want %q", themeOrder[s.popup.sel], was)
	}
	at := s.popup.sel
	s.move(0, 1)
	if want := themeOrder[(at+1)%n]; s.cfg.Theme.Name != want {
		t.Errorf("down: theme %q, want %q at once", s.cfg.Theme.Name, want)
	}
	s.press(ctlBack)
	if s.popup != nil || s.closing || s.dialog != nil || s.cfg.Theme.Name != was || s.changed() {
		t.Errorf("back: popup %v, theme %q, changed %v; want the old theme", s.popup != nil, s.cfg.Theme.Name, s.changed())
	}
	s.press(ctlConfirm)
	s.press(ctlNextPage)
	if want := min(at+popupVisible, n-1); s.popup.sel != want || s.page != pageColors {
		t.Errorf("RB: item %d on page %d, want %d and the same page", s.popup.sel, s.page, want)
	}
	for range n {
		s.press(ctlPrevPage)
	}
	if s.popup.sel != 0 {
		t.Errorf("LB to the start: item %d", s.popup.sel)
	}
	s.move(0, -1)
	if s.popup.sel != n-1 {
		t.Errorf("up from the first: item %d, want the last", s.popup.sel)
	}
	s.apply(settingsInput{dy: 1, held: true})
	if s.popup.sel != n-1 {
		t.Errorf("down held on the last: item %d, want it stays", s.popup.sel)
	}
	s.press(ctlSave)
	if s.popup == nil {
		t.Error("Start closed the list")
	}
	s.press(ctlConfirm)
	if s.popup != nil || s.cfg.Theme.Name != themeOrder[n-1] || !s.changed() {
		t.Errorf("confirm: theme %q, want %q", s.cfg.Theme.Name, themeOrder[n-1])
	}
}

// Part's list has every part with its color, and choosing one changes no theme
func TestPartList(t *testing.T) {
	s := popupState(t, "part")
	items := s.popup.items(&s.cfg)
	if len(items) != len(themeParts) {
		t.Fatalf("%d items for %d parts", len(items), len(themeParts))
	}
	for i, p := range themeParts {
		if sw := s.popup.row.swatches(&s.cfg, i); len(sw) != 1 || sw[0] != p.get(GetTheme(s.cfg.Theme.Name)) {
			t.Errorf("%s: colors %v", p.key, sw)
		}
	}
	s.move(0, 1)
	s.move(0, 1)
	s.press(ctlConfirm)
	if s.colors.part != 2 || s.changed() {
		t.Errorf("part %d, changed %v; want the third part and no change", s.colors.part, s.changed())
	}
}

// The grid shows a color at once, makes one custom theme however many it passes, and Back leaves none
func TestColorGrid(t *testing.T) {
	s := popupState(t, "pick_color")
	was := s.cfg.Theme.Name
	part := func() Color { return themeParts[s.colors.part].get(GetTheme(s.cfg.Theme.Name)) }
	first := part()
	if s.popup.sel != nearestColor(gridColors, first) || s.changed() {
		t.Errorf("opens on %d, changed %v; want the nearest color and no change", s.popup.sel, s.changed())
	}
	for _, d := range [][2]int{{1, 0}, {1, 0}, {0, 1}, {0, 1}, {0, -1}} {
		s.move(d[0], d[1])
		if part() != s.popup.colors[s.popup.sel] {
			t.Fatalf("move %v: part %v, want %v", d, part(), s.popup.colors[s.popup.sel])
		}
	}
	if len(customThemes) != 1 || s.cfg.Theme.Name != "custom_1" {
		t.Errorf("themes %v, using %q; want custom_1 alone", slices.Collect(maps.Keys(customThemes)), s.cfg.Theme.Name)
	}
	s.press(ctlBack)
	if len(customThemes) != 0 || s.cfg.Theme.Name != was || part() != first || s.changed() || slices.Contains(themeOrder, "custom_1") {
		t.Errorf("back: %d custom themes, theme %q, changed %v; want all as before", len(customThemes), s.cfg.Theme.Name, s.changed())
	}
	s.press(ctlConfirm)
	s.press(ctlConfirm)
	if part() != first || s.popup != nil || s.changed() {
		t.Errorf("confirm with no move: %v, changed %v; want the part's own color %v", part(), s.changed(), first)
	}
	s.press(ctlConfirm)
	s.move(1, 0)
	want := s.popup.colors[s.popup.sel]
	s.press(ctlConfirm)
	if part() != want || s.popup != nil || !s.changed() {
		t.Errorf("confirm: %v, want the marked color %v", part(), want)
	}
	mine := part()
	s.press(ctlConfirm)
	s.move(0, 1)
	s.press(ctlBack)
	if part() != mine || len(customThemes) != 1 {
		t.Errorf("back in a custom theme: %v, want %v", part(), mine)
	}
	if got := s.colors.sliders(&s.cfg); got != toHSL(mine) {
		t.Errorf("sliders %v, want %v", got, toHSL(mine))
	}
}

// The grid's edges: hues go round, light and dark stop
func TestColorGridEdges(t *testing.T) {
	if len(gridColors) != gridCols*gridRows {
		t.Fatalf("%d colors, want %d", len(gridColors), gridCols*gridRows)
	}
	if w, b := gridColors[0], gridColors[(gridRows-1)*gridCols]; w != c(255, 255, 255) || b != c(0, 0, 0) {
		t.Errorf("the first column goes from %v to %v, want white to black", w, b)
	}
	s := popupState(t, "pick_color")
	s.popup.sel = 0
	s.move(-1, 0)
	if s.popup.sel != gridCols-1 {
		t.Errorf("left from the first: %d", s.popup.sel)
	}
	s.move(0, -1)
	if s.popup.sel != gridCols-1 {
		t.Errorf("up from the top: %d", s.popup.sel)
	}
	for range gridRows + 2 {
		s.move(0, 1)
	}
	if s.popup.sel != gridCols*gridRows-1 {
		t.Errorf("down to the bottom: %d", s.popup.sel)
	}
	for _, sz := range [][2]int32{{1280, 720}, {3840, 2160}} {
		u, w, h := settingsSize(sz[0], sz[1])
		l := layoutSettings(w, h, u, len(pageLabels))
		area := irect{l.rows[1].X, l.rows[1].Y, l.rows[1].W, l.rows[len(l.rows)-1].Y + u - l.rows[1].Y}
		for i := range gridColors {
			rc := gridCell(l, i)
			if !area.contains(rc) || rc.W < u/2 || rc.H < u/2 {
				t.Errorf("%v: cell %d %v outside %v or too small", sz, i, rc, area)
			}
			if i > 0 && rc.overlaps(gridCell(l, i-1)) {
				t.Errorf("%v: cells %d and %d overlap", sz, i-1, i)
			}
		}
	}
}

// A deleted theme's name can go to a new one before Save: Back brings back what was there
func TestGridAfterDelete(t *testing.T) {
	s, _ := colorsState(t)
	setCustomTheme("custom_1", customTheme{base: "nord", parts: map[string]Color{"keys": c(1, 2, 3)}})
	sortThemes()
	s.colors.markSaved()
	s.cfg.Theme.Name = "custom_1"
	s.colors.deleteTheme(&s.cfg)
	t.Cleanup(func() { delete(Themes, "custom_1") }) // a Save would
	was := Themes["custom_1"]
	focusRow(t, s, "pick_color")
	s.press(ctlConfirm)
	s.move(1, 0)
	if s.cfg.Theme.Name != "custom_1" || Themes["custom_1"] == was {
		t.Fatal("the new theme did not take the free name")
	}
	s.press(ctlBack)
	if got, ok := Themes["custom_1"]; !ok || got != was || len(customThemes) != 0 || !slices.Equal(s.colors.removed(), []string{"custom_1"}) {
		t.Errorf("back: theme there %v, same %v, removed %v", ok, got == was, s.colors.removed())
	}
}

// A theme's swatches are the colors it is known by, the strongest first: Virtual Boy is red, not black
func TestThemeSwatches(t *testing.T) {
	noCustomThemes(t)
	s := newSettingsState(DefaultConfig())
	row := s.pageRows()[0]
	for i, name := range themeOrder {
		th, sw := Themes[name], row.swatches(&s.cfg, i)
		if len(sw) < 2 || len(sw) > maxNotable || !slices.Contains(sw, th.KeyBg) {
			t.Errorf("%s: swatches %v, want 2 to %d with the keys' color", name, sw, maxNotable)
		}
		for j, a := range sw {
			if slices.Contains(sw[j+1:], a) {
				t.Errorf("%s: %v twice", name, a)
			}
		}
	}
	for name, first := range map[string]Color{"virtualboy": c(255, 0, 0), "matrix": c(0, 255, 65), "terminal": c(85, 255, 85), "vapor": c(100, 255, 218)} {
		if sw := row.swatches(&s.cfg, slices.Index(themeOrder, name)); sw[0] != first {
			t.Errorf("%s: %v first, want %v", name, sw, first)
		}
	}
}

// With every slot used the grid does not open on a built-in theme
func TestColorGridNoRoom(t *testing.T) {
	s, _ := colorsState(t)
	for n := 1; n <= themeSlots; n++ {
		setCustomTheme(slotName(n), customTheme{base: "nord", parts: map[string]Color{}})
	}
	sortThemes()
	focusRow(t, s, "pick_color")
	s.press(ctlConfirm)
	if s.popup != nil {
		t.Error("the grid opened with no room for a theme")
	}
}

// The window's close button with a popup open drops what it was showing
func TestCloseWithPopup(t *testing.T) {
	s := popupState(t, "pick_color")
	s.move(1, 1)
	s.requestClose()
	if s.popup != nil || !s.closing || len(customThemes) != 0 {
		t.Errorf("popup %v, closing %v, %d custom themes", s.popup != nil, s.closing, len(customThemes))
	}
}

func TestPopupTop(t *testing.T) {
	for _, tc := range []struct{ sel, n, want int }{{0, 90, 0}, {5, 90, 0}, {6, 90, 1}, {89, 90, 80}, {85, 90, 80}, {3, 4, 0}, {10, 11, 1}} {
		if got := popupTop(tc.sel, tc.n); got != tc.want {
			t.Errorf("popupTop(%d, %d) = %d, want %d", tc.sel, tc.n, got, tc.want)
		}
	}
}

// Width, Position and Edge Gap show the keyboard to scale on a small screen; other rows show it as large as fits
func TestOnScreen(t *testing.T) {
	s := newSettingsState(DefaultConfig())
	for _, r := range s.pageRows() {
		focusRow(t, s, r.key)
		if want := r.key == "scale" || r.key == "position" || r.key == "margin"; s.onScreen() != want {
			t.Errorf("%s: on a small screen %v, want %v", r.key, s.onScreen(), want)
		}
	}
	screen := screenBox(irect{100, 50, 1600, 450})
	if screen.H != 450 || screen.W != 800 || screen.X != 500 {
		t.Fatalf("screen %v", screen)
	}
	for _, pct := range []int32{30, 50, 100} {
		at := onScreenAt(3840*pct/100, 800*pct/100, 3840, 0, screen, false)
		if d := at.W - screen.W*pct/100; d < -1 || d > 1 || at.Y+at.H != screen.Y+screen.H || !screen.contains(at) {
			t.Errorf("%d %%: %v on %v", pct, at, screen)
		}
		if top := onScreenAt(3840*pct/100, 800*pct/100, 3840, 0, screen, true); top.Y != screen.Y || top.H != at.H {
			t.Errorf("%d %% at the top: %v", pct, top)
		}
	}
	// the screen is 800 wide for 3840: a gap of 192 is 40, and a huge one stops at the far edge
	for _, tc := range []struct {
		margin int32
		top    bool
		y      int32
	}{{192, false, screen.Y + screen.H - 83 - 40}, {192, true, screen.Y + 40}, {10000, false, screen.Y}, {10000, true, screen.Y + screen.H - 83}} {
		if at := onScreenAt(1920, 400, 3840, tc.margin, screen, tc.top); at.Y != tc.y || !screen.contains(at) {
			t.Errorf("margin %d, top %v: %v, want y %d", tc.margin, tc.top, at, tc.y)
		}
	}
	if at := onScreenAt(100, 100, 0, 0, screen, false); at.W != 0 {
		t.Errorf("no monitor width: %v", at)
	}
}
