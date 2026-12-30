package main

// The settings window's state and what each control does to it. No SDL here.

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Texts the window shows beside the rows
const (
	unsavedNote     = "Unsaved Changes"
	noChangesNote   = "No Changes"
	restartingNote  = "Saved. Restarting the Keyboard"
	savedNote       = "Saved"
	nextStartNote   = "Saved. Applies to the Next Start"
	noRestartNote   = "Saved. The Keyboard Could Not Restart"
	notBackNote     = "Saved. The Keyboard Did Not Come Back"
	tookFileNote    = "Using the File's Values"
	movedTag        = "Moved"
	conflictTitle   = "Changed in the File"
	notSavedTitle   = "Not Saved"
	notDeletedTitle = "Theme Not Deleted"
	keepMineChoice  = "Keep Mine"
	useFileChoice   = "Use File"
	saveChoice      = "Save"
	discardChoice   = "Discard"
	revertChoice    = "Revert"
	revertTitle     = "Revert This Page?"
	revertedNote    = "Page Reverted"
	notRevertTitle  = "Not Reverted"
	notRevertLine   = "The saved values clash with a change on another page."
	backChoice      = "Back"
	dialogPickText  = "Choose"
	dialogBackText  = "Back"
)

// saveStore is the file Save edits and the keyboard that reads it
type saveStore interface {
	read() (saveFile, error)
	write(f saveFile, changes []configChange) error
	keyboard() bool                             // a running keyboard reads this file and can restart
	restart()                                   // restarts it; the result comes back through restarted
	readTheme(name string) (customTheme, error) // fs.ErrNotExist when it has no file
	writeTheme(name string, ct customTheme) error
	removeTheme(name string) error
}

type dialogKind int

const (
	dialogConflict dialogKind = iota
	dialogUnsaved
	dialogRevert
	dialogError
)

// settingsDialog is a question over the rows; every input goes to it while open
type settingsDialog struct {
	kind    dialogKind
	title   string
	lines   []string
	choices []string
	sel     int
}

type settingsState struct {
	orig, cfg Config
	rows      []settingsRow
	colors    *themeEditor
	page      int
	focus     []int           // the focused row on each page, kept across page changes
	moved     map[string]bool // actions a swap moved since the window opened, shown until Save
	note      string          // a line in the title bar, e.g. what Save did
	closing   bool
	dialog    *settingsDialog
	popup     *settingsPopup
	noPad     bool      // no pad is connected: nothing works but closing
	closeNext bool      // Save from the close dialog met a conflict: close once it writes
	store     saveStore // nil: Save does nothing
}

func newSettingsState(orig Config) *settingsState {
	s := &settingsState{focus: make([]int, len(pageLabels)), moved: map[string]bool{}, colors: newThemeEditor()}
	s.reset(orig, orig)
	return s
}

// reset takes a new original and edit, as after a Save; the rows are built
// again (a custom value joins the choices) and each page keeps its focus
func (s *settingsState) reset(orig, cfg Config) {
	s.orig, s.cfg, s.rows = orig, cfg, append(settingsRows(orig), s.colors.rows()...)
	s.colors.keep(cfg.Theme.Name)
	shown := s.page
	for p := range s.focus {
		s.page = p
		s.focus[p] = max(min(s.focus[p], len(s.pageRows())-1), 0)
	}
	s.page = shown
}

// pageRows are the rows on the shown page, in order
func (s *settingsState) pageRows() []settingsRow {
	var out []settingsRow
	for _, r := range s.rows {
		if r.page == s.page {
			out = append(out, r)
		}
	}
	return out
}

func (s *settingsState) focused() settingsRow { return s.pageRows()[s.focus[s.page]] }

// changed says whether Save would write anything
func (s *settingsState) changed() bool {
	return len(configChanges(s.orig, s.cfg)) > 0 || s.colors.changed()
}

// pageHas says whether a change is to a row of the shown page. The Mouse row
// sets two keys, and the Theme row is on two pages.
func (s *settingsState) pageHas(ch configChange) bool {
	key := ch.key
	switch {
	case ch.section == "theme" && key == "name":
		key = "theme"
	case ch.section == "mouse" && key == "enabled", key == "mouse_stick":
		key = "mouse"
	}
	return slices.ContainsFunc(s.pageRows(), func(r settingsRow) bool { return r.key == key })
}

// pageChanged says whether the shown page has something to revert
func (s *settingsState) pageChanged() bool {
	return s.page == pageColors && s.colors.changed() || slices.ContainsFunc(configChanges(s.orig, s.cfg), s.pageHas)
}

// revertPage puts the shown page back as saved; the other pages keep their
// changes. On Colors that is every theme edited or deleted since the Save.
func (s *settingsState) revertPage() {
	var b strings.Builder
	for _, ch := range configChanges(s.orig, s.cfg) {
		if !s.pageHas(ch) {
			b.WriteString("[" + ch.section + "]\n" + ch.key + " = " + ch.value + "\n")
		}
	}
	cfg := s.orig
	_, _ = parseINIKeys(strings.NewReader(b.String()), &cfg)
	if len(checkConfig(cfg)) > 0 && len(checkConfig(s.cfg)) == 0 {
		s.dialog = &settingsDialog{kind: dialogError, title: notRevertTitle, lines: []string{notRevertLine}, choices: []string{backChoice}}
		return
	}
	s.cfg = cfg
	if s.page == pageColors {
		s.colors.undoAll()
	}
	s.colors.keep(cfg.Theme.Name) // deleted on Colors, wanted again
	if s.page == pageButtons {
		clear(s.moved)
	}
	s.note = revertedNote
}

// change steps the focused row; fine steps sliders by one grid unit
func (s *settingsState) change(dir int, fine bool) {
	if len(s.pageRows()) == 0 {
		return // the pad test: no rows
	}
	step := 0
	if fine {
		step = 1
	}
	before := s.cfg.Gamepad.Buttons
	changeRowBy(s.focused(), &s.cfg, dir, step)
	for _, a := range buttonActions {
		if a.key != s.focused().key && *a.field(&before) != *a.field(&s.cfg.Gamepad.Buttons) {
			s.moved[a.key] = true
		}
	}
	s.note = ""
}

// stepRow is the row dy from at, of n. A push past an end goes to the other end; a held
// direction stops there, so it cannot run past the row it was held for.
func stepRow(at, dy, n int, held bool) int {
	if held {
		return min(max(at+dy, 0), n-1)
	}
	return ((at+dy)%n + n) % n
}

// navigate moves the focus up and down and changes the value left and right
func (s *settingsState) navigate(dx, dy int, fine, held bool) {
	if n := len(s.pageRows()); dy != 0 && n > 0 {
		s.focus[s.page] = stepRow(s.focus[s.page], dy, n, held)
	}
	if dx != 0 {
		s.change(dx, fine)
	}
}

// control runs one window control
func (s *settingsState) control(c settingsControl, fine bool) {
	n := len(pageLabels)
	switch c {
	case ctlConfirm:
		if rows := s.pageRows(); len(rows) > 0 && s.focused().open != nil {
			s.focused().open(s, s.focused())
			return
		} else if len(rows) > 0 && s.focused().kind == rowAction {
			s.focused().run(&s.cfg)
			s.note = ""
			return
		}
		s.change(1, fine)
	case ctlBack:
		s.requestClose()
	case ctlLeaveTest:
		if s.page == pageTest {
			s.page = pageButtons
		}
	case ctlPrevPage:
		s.page = (s.page + n - 1) % n
	case ctlNextPage:
		s.page = (s.page + 1) % n
	case ctlSave:
		s.save()
	case ctlRevert:
		if s.pageChanged() {
			s.dialog = &settingsDialog{kind: dialogRevert, title: revertTitle, choices: []string{revertChoice, backChoice}}
		}
	case ctlNone:
	}
}

// settingsInput is one input from the pad
type settingsInput struct {
	ctl    settingsControl
	dx, dy int
	fine   bool
	held   bool // dx, dy: from holding the direction
}

// padReport takes the pad's state, then its inputs
func (s *settingsState) padReport(open bool, ins []settingsInput) {
	s.noPad = !open
	for _, in := range ins {
		s.apply(in)
	}
}

func (s *settingsState) apply(in settingsInput) {
	if s.noPad {
		return // pressed just before the pad went: the banner is up
	}
	if s.dialog != nil {
		s.dialogInput(in)
		return
	}
	if s.popup != nil {
		s.popupInput(in)
		return
	}
	if s.page == pageTest && in.ctl != ctlLeaveTest {
		return // the buttons and sticks are being tested
	}
	if in.ctl != ctlNone {
		s.control(in.ctl, in.fine)
		return
	}
	s.navigate(in.dx, in.dy, in.fine, in.held)
}

const sdlkEscape = 0x1b // SDL's key code

// settingsGrab decides when the window grabs and lets go of the pad. It
// grabs only with the window focused (a window under a fullscreen game must
// not take the game's pad), and never with a button held, for at most
// grabWait; it lets go when focus goes, again once every button is up.
type settingsGrab struct {
	grabbed bool
	since   time.Time // a grab or ungrab waiting for the buttons
}

const grabWait = 500 * time.Millisecond

// step returns what to do now: grab, ungrab, or neither
func (g *settingsGrab) step(now time.Time, padOpen, setting, focused, anyHeld bool) (grab, ungrab bool) {
	if !padOpen {
		g.grabbed, g.since = false, time.Time{} // a closed fd holds no grab
		return false, false
	}
	want := setting && focused
	if want == g.grabbed {
		g.since = time.Time{}
		return false, false
	}
	if g.since.IsZero() {
		g.since = now
	}
	if anyHeld && now.Sub(g.since) < grabWait {
		return false, false
	}
	g.grabbed, g.since = want, time.Time{}
	return want, !want
}

// settingsSources are the files and pad the window uses
type settingsSources struct {
	load       string // the file to read; "" = the usual search
	save       string // where Save writes
	device     string // the pad to open first; "" = auto-detect
	deviceFlag bool   // device came from --device: no auto-detect when it fails
	monW       int32  // the keyboard's monitor width; 0 = the window's primary monitor
	daemon     bool   // the keyboard runs as a daemon: its legend has On/Off
	// keyboardFile: the running keyboard reads the save file, so a Save
	// restarts it (not when --config names another file)
	keyboardFile bool
}

// chooseSources takes what the running keyboard reports (info, when it
// answered) unless the command line names its own file or pad
func chooseSources(info map[string]string, configFlag, deviceFlag string) settingsSources {
	var s settingsSources
	if info != nil {
		s = settingsSources{load: info["load"], save: info["save"], device: info["device"]}
		if w, err := strconv.Atoi(info["monw"]); err == nil && w > 0 {
			s.monW = int32(min(w, math.MaxInt32)) //nolint:gosec // G115: capped
		}
		s.daemon = info["daemon"] == "true"
	}
	if configFlag != "" {
		s.load, s.save = configFlag, configFlag
	}
	if s.save == "" {
		s.save = UserConfigPath()
	}
	if deviceFlag != "" {
		s.device, s.deviceFlag = deviceFlag, true
	}
	s.keyboardFile = info != nil && info["save"] == s.save
	return s
}

// footerItem is one control hint: the pad places (or key names) and what they do
type footerItem struct {
	places []string // config names of the pad's places, or key names when keys is set
	text   string
	keys   bool
	arrows bool // "+" and the d-pad's left/right after the buttons: held with them
	clock  bool // a clock after the buttons: hold them
}

// noPadFooter is the one control with no pad
func noPadFooter() []footerItem {
	return []footerItem{{places: []string{"Click"}, text: "Close", keys: true}}
}

// The banner over the window while no pad is connected
const (
	noPadTitle   = "Gamepad Required"
	noPadConnect = "Connect a gamepad to change settings."
	noPadClose   = "Click here to close."
	noPadLoss    = "Closing now loses your unsaved changes."
)

// noPadLines is the banner's text, with a warning when closing loses changes
func (s *settingsState) noPadLines() []string {
	if s.changed() {
		return []string{noPadConnect, noPadClose, noPadLoss}
	}
	return []string{noPadConnect, noPadClose}
}

// settingsFooter lists the control hints, most needed first, so the draw
// can drop from the end when the line is too narrow
func settingsFooter(confirm, back string, hasWest, revert bool) []footerItem {
	items := []footerItem{
		{places: []string{confirm}, text: "Change"}, {places: []string{back}, text: "Close"},
		{places: []string{"lb", "rb"}, text: "Page"}, {places: []string{"start"}, text: "Save"}}
	if revert {
		items = append(items, footerItem{places: []string{"y"}, text: "Revert"})
	}
	if hasWest {
		items = append(items, footerItem{places: []string{"x"}, text: "Fine", arrows: true})
	}
	return items
}
