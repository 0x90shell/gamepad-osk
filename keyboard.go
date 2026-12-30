package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
)

type KeyboardState struct {
	Layout          [][]KeyDef
	CursorRow       int
	CursorCol       int
	ShiftActive     bool
	ShiftHeld       bool // true when held via gamepad trigger (not auto-released)
	CapsActive      bool
	KeyboardLock    bool // physical Caps Lock is on
	CtrlActive      bool
	AltActive       bool
	AltGrActive     bool
	MetaActive      bool
	LongPressStart  time.Time
	LongPressActive bool
	longPressAt     [2]int           // the key the hold started on
	HoldStep        int              // steps of the hold's clock filled, on holds over 1 s
	MouseOff        bool             // the mouse is off: Shift+Up/Down go to the PC
	now             func() time.Time // the app's clock; nil is time.Now
	AccentPopup     *AccentPopupState
	SkipPress       bool // popup canceled, the next release types nothing
	LoneSuper       bool // Super hold fired, sent alone
	OpenSettings    bool // Theme hold fired: open the settings window
	MouseMode       bool // the pad drives the mouse; the keys are not in use
	ModeHold        bool // the close button is held past the hint: the bar shows its clock
	ModeFill        int  // steps of that clock filled
	targetX         float64
	targetXSet      bool

	// Alt+Tab cycling: Alt held at OS level across multiple Tab presses
	AltTabHeld    bool
	AltTabLastTab time.Time // last Tab press, for auto-release timeout

	// Badges, Glyphs, PopupHint, SuperHint and the legends are replaced whole (padMarks),
	// never changed in place: a published frame reads them.
	// Badges are the pad icons or name chips on keys.
	Badges map[int]KeyBadge
	// Glyphs are the generic glyphs. PopupHint is the popup's status bar hint; SuperHint the press chip key hints start with.
	Glyphs               map[int]HintItem
	PopupHint, SuperHint []HintItem
	CloseHint            []HintItem // the close button's chip, for the mode hold's hint
	IdleHint             []HintItem // shown when the cursor's key has no hint: close, and mouse mode
	// Legend is what the other buttons do (legend = true).
	Legend []LegendItem
	// MouseLegend is the mouse mode strip, shown whatever legend says.
	MouseLegend []LegendItem

	// Visual flash for shortcut keys
	FlashCode  int
	FlashUntil time.Time

	// Callbacks for the Theme key
	OnThemeCycle        func()
	OnThemeCycleReverse func()

	// Callbacks for live mouse sensitivity adjustment (Shift+↑/↓)
	OnSensitivityUp   func()
	OnSensitivityDown func()

	OnNotice func(msg string)
}

type AccentPopupState struct {
	Accents  []AccentDef
	Selected int
}

func NewKeyboardState(layout [][]KeyDef) *KeyboardState {
	return &KeyboardState{
		Layout:    layout,
		CursorRow: 2,
		CursorCol: 1, // land on 'q'
	}
}

// cursorSpot names the cursor's key for a restart: its row and key code, unique within a row
func (kb *KeyboardState) cursorSpot() string {
	return fmt.Sprintf("%d,%d", kb.CursorRow, kb.CurrentKey().Code)
}

// restoreCursor puts the cursor on the key cursorSpot named, wherever the layout has it in that row now.
// A key that is gone leaves the cursor as it is.
func (kb *KeyboardState) restoreCursor(spot string) {
	var row, code int
	if n, _ := fmt.Sscanf(spot, "%d,%d", &row, &code); n != 2 || row < 0 || row >= len(kb.Layout) {
		return
	}
	if col := slices.IndexFunc(kb.Layout[row], func(k KeyDef) bool { return k.Code == code }); col >= 0 {
		kb.CursorRow, kb.CursorCol = row, col
	}
}

func (kb *KeyboardState) Navigate(dx, dy int) {
	if kb.AccentPopup != nil {
		newIdx := kb.AccentPopup.Selected + dx
		if newIdx >= 0 && newIdx < len(kb.AccentPopup.Accents) {
			kb.AccentPopup.Selected = newIdx
		}
		return
	}
	if dy != 0 {
		if !kb.targetXSet {
			kb.targetX = kb.keyCenterX(kb.CursorRow, kb.CursorCol)
			kb.targetXSet = true
		}
		kb.CursorRow = (kb.CursorRow + dy + len(kb.Layout)) % len(kb.Layout)
		kb.CursorCol = kb.findClosestCol(kb.CursorRow, kb.targetX)
	} else if dx != 0 {
		row := kb.Layout[kb.CursorRow]
		kb.CursorCol = (kb.CursorCol + dx + len(row)) % len(row)
		kb.targetXSet = false
	}
}

func (kb *KeyboardState) keyCenterX(rowIdx, colIdx int) float64 {
	x := 0.0
	for i, key := range kb.Layout[rowIdx] {
		if i == colIdx {
			return x + key.Width/2.0
		}
		x += key.Width
	}
	return x
}

func (kb *KeyboardState) findClosestCol(rowIdx int, targetX float64) int {
	bestCol := 0
	bestDist := math.Inf(1)
	x := 0.0
	for i, key := range kb.Layout[rowIdx] {
		center := x + key.Width/2.0
		dist := math.Abs(center - targetX)
		if dist < bestDist {
			bestDist = dist
			bestCol = i
		}
		x += key.Width
	}
	return bestCol
}

func (kb *KeyboardState) CurrentKey() KeyDef {
	row := kb.Layout[kb.CursorRow]
	col := kb.CursorCol
	if col >= len(row) {
		col = len(row) - 1
	}
	return row[col]
}

func (kb *KeyboardState) DisplayLabel(key KeyDef) string {
	if kb.AltGrActive && key.AltGrLabel != "" {
		return key.AltGrLabel
	}
	if l := kb.ShiftLabelOf(key); kb.Shifted(key) && l != "" {
		return l
	}
	return key.Label
}

// isLetter is true for the keys Caps changes: a letter with its capital on Shift, such as a or ä, not ß or the French é.
func isLetter(key KeyDef) bool {
	return key.ShiftLabel != "" && key.Label != key.ShiftLabel && strings.ToUpper(key.Label) == key.ShiftLabel
}

// Shifted reports whether key gets its Shift meaning. Caps changes letters only, as on a PC keyboard. Other keys follow Shift.
func (kb *KeyboardState) Shifted(key KeyDef) bool {
	if kb.AltGrActive && key.AltGrLabel != "" {
		return false // AltGr with Shift would type something the key does not show
	}
	if isLetter(key) {
		return kb.ShiftActive != kb.CapsActive
	}
	return kb.ShiftActive
}

// AccentText is the accent as typed: a capital with Caps on, except letters with no single capital (ß).
func (kb *KeyboardState) AccentText(a AccentDef) (string, int) {
	if !kb.CapsActive {
		return a.Label, a.Codepoint
	}
	up := strings.ToUpper(a.Label)
	return up, int([]rune(up)[0])
}

func (kb *KeyboardState) PressCurrent(inj *Injector) {
	if kb.AccentPopup != nil {
		_, cp := kb.AccentText(kb.AccentPopup.Accents[kb.AccentPopup.Selected])
		if inj != nil {
			inj.TypeUnicode(cp)
		}
		kb.CloseAccentPopup()
		if !kb.ShiftHeld { // tapped Shift is used up
			kb.ShiftActive = false
		}
		kb.clearArmed()
		return
	}

	key := kb.CurrentKey()
	if key.IsModifier {
		kb.toggleModifier(key)
		return
	}

	// Paste, or Copy when shifted
	if key.Label == "Paste" {
		if kb.ShiftActive {
			if inj != nil {
				inj.PressShortcut(KEY_C, []int{KEY_LEFTCTRL})
			}
			if !kb.ShiftHeld { // a held trigger keeps Shift on
				kb.ShiftActive = false
			}
		} else if inj != nil {
			inj.PressShortcut(KEY_V, []int{KEY_LEFTCTRL})
		}
		kb.clearArmed()
		return
	}

	// Theme key: cycle theme (shift = reverse)
	if key.Label == themeKeyLabel {
		if kb.ShiftActive {
			if kb.OnThemeCycleReverse != nil {
				kb.OnThemeCycleReverse()
			}
			if !kb.ShiftHeld {
				kb.ShiftActive = false
			}
		} else if kb.OnThemeCycle != nil {
			kb.OnThemeCycle()
		}
		kb.clearArmed()
		return
	}

	shiftOn := kb.Shifted(key)

	// Alt stays held across Tab presses
	if key.Label == "AltTab" && !shiftOn {
		if !kb.AltTabHeld {
			if inj != nil {
				inj.HoldKey(KEY_LEFTALT)
			}
			kb.AltTabHeld = true
		}
		kb.AltTabLastTab = time.Now()
		if inj != nil {
			inj.PressKey(KEY_TAB, nil)
		}
		kb.clearArmed()
		return
	}

	// Release held Alt if pressing any other key
	kb.ReleaseAltTab(inj)

	// Shift+↑/↓: adjust mouse sensitivity instead of sending key
	if shiftOn && kb.mouseSpeedKey(key) {
		if key.Code == KEY_UP && kb.OnSensitivityUp != nil {
			kb.OnSensitivityUp()
		} else if key.Code == KEY_DOWN && kb.OnSensitivityDown != nil {
			kb.OnSensitivityDown()
		}
		if !kb.ShiftHeld {
			kb.ShiftActive = false
		}
		kb.clearArmed()
		return
	}

	// Shortcut row: default sends the key or its combo, Shift sends the F-key.
	// Home, End, PgUp, PgDn and F-keys take armed modifiers. Fixed shortcuts and media keys do not.
	if len(key.Combo) > 0 || key.ShiftCode != 0 {
		code, mods := key.Code, key.Combo
		if shiftOn && key.ShiftCode != 0 {
			code, mods = key.ShiftCode, kb.armedMods()
		} else if len(key.Combo) == 0 && code != KEY_PLAYPAUSE && code != KEY_MUTE {
			mods = kb.armedMods()
		}
		if !kb.blockRisky(code) && inj != nil {
			inj.PressShortcut(code, mods)
		}
		if !kb.ShiftHeld {
			kb.ShiftActive = false
		}
		kb.clearArmed()
		return
	}

	code := key.Code
	armed := kb.armedMods()

	var mods []int
	// No Shift on Esc and Delete: Shift+Delete deletes past the trash in file managers.
	if kb.sendShift(key, shiftOn, len(armed) > 0) && code != KEY_ESC && code != KEY_DELETE {
		mods = append(mods, KEY_LEFTSHIFT)
	}
	mods = append(mods, armed...)

	switch shown := kb.DisplayLabel(key); {
	case kb.blockRisky(code) || inj == nil:
	case kb.KeyboardLock && capsChanges(key, shown) && !kb.CtrlActive && !kb.AltActive && !kb.MetaActive &&
		inj.typeText(int([]rune(shown)[0])): // else the capital: codes do not work with Caps Lock on
	default:
		inj.PressKey(code, mods)
	}

	if kb.ShiftActive && !kb.ShiftHeld {
		kb.ShiftActive = false
	}
	kb.clearArmed()
}

// capsChanges is true for a small letter the desktop makes a capital with Caps Lock on, whatever Shift says: ß, µ, the French é
func capsChanges(key KeyDef, shown string) bool {
	r := []rune(shown)
	return len(r) == 1 && unicode.IsLower(r[0]) && (shown != key.Label || !isLetter(key))
}

// sendShift reports whether key goes out with Shift. Caps Lock on the real keyboard flips letter case,
// so plain letters go out with Shift flipped. A shortcut (Ctrl, Alt or Super armed) goes out as is.
func (kb *KeyboardState) sendShift(key KeyDef, shiftOn, armed bool) bool {
	if kb.KeyboardLock && isLetter(key) && !armed {
		return !shiftOn
	}
	return shiftOn
}

// riskyCombos are the keys that, with Ctrl+Alt, can strand a couch user with no keyboard. They are not sent.
var riskyCombos = map[int]bool{
	KEY_ESC:       true, // KDE kill-window mode: the next click kills a window
	KEY_BACKSPACE: true, // X11 with zap on: ends the session
	// F1 to F12: switch to a text console, where this keyboard cannot show
	KEY_F1: true, KEY_F2: true, KEY_F3: true, KEY_F4: true, KEY_F5: true, KEY_F6: true,
	KEY_F7: true, KEY_F8: true, KEY_F9: true, KEY_F10: true, KEY_F11: true, KEY_F12: true,
}

// blockRisky reports a risky Ctrl+Alt combo and says so in the status bar.
// The caller sends nothing. Armed modifiers are used up.
func (kb *KeyboardState) blockRisky(code int) bool {
	if !riskyCombos[code] || !kb.CtrlActive || !kb.AltActive && !kb.AltGrActive { // AltGr is an Alt on a US desktop
		return false
	}
	if kb.OnNotice != nil {
		kb.OnNotice("Blocked Risky Combo")
	}
	return true
}

func (kb *KeyboardState) armedMods() []int {
	var mods []int
	if kb.CtrlActive {
		mods = append(mods, KEY_LEFTCTRL)
	}
	if kb.AltActive {
		mods = append(mods, KEY_LEFTALT)
	}
	if kb.AltGrActive {
		mods = append(mods, KEY_RIGHTALT)
	}
	if kb.MetaActive {
		mods = append(mods, KEY_LEFTMETA)
	}
	return mods
}

// clearArmed ends the armed Ctrl, Alt, AltGr and Super. Any key but a modifier uses them up.
func (kb *KeyboardState) clearArmed() {
	kb.CtrlActive = false
	kb.AltActive = false
	kb.AltGrActive = false
	kb.MetaActive = false
}

// CheckAltTabTimeout auto-releases Alt if the cycling has been idle too long.
// Returns true if Alt was released.
func (kb *KeyboardState) CheckAltTabTimeout(inj *Injector) bool {
	if kb.AltTabHeld && time.Since(kb.AltTabLastTab) >= 3*time.Second {
		kb.ReleaseAltTab(inj)
		return true
	}
	return false
}

// ReleaseAltTab releases held Alt from Alt+Tab cycling if active.
func (kb *KeyboardState) ReleaseAltTab(inj *Injector) {
	if !kb.AltTabHeld {
		return
	}
	if inj != nil {
		inj.ReleaseKey(KEY_LEFTALT)
	}
	kb.AltTabHeld = false
}

func (kb *KeyboardState) clock() time.Time {
	if kb.now != nil {
		return kb.now()
	}
	return time.Now()
}

// HasHold says whether holding the press button on key does something else
// than a tap: Super and Theme always, a vowel while Shift is on (the accent popup)
func (kb *KeyboardState) HasHold(key KeyDef) bool {
	return key.ModifierType == "meta" || key.Label == themeKeyLabel || len(key.Accents) > 0 && kb.ShiftActive
}

func (kb *KeyboardState) StartLongPress() {
	if kb.HasHold(kb.CurrentKey()) {
		kb.LongPressStart = kb.clock()
		kb.LongPressActive = true
		kb.HoldStep = 0
		kb.longPressAt = [2]int{kb.CursorRow, kb.CursorCol}
	}
}

func (kb *KeyboardState) CancelLongPress() {
	kb.LongPressActive = false
	kb.HoldStep = 0
}

// themeTapMax ends a tap on Theme: after it the clock fills
const themeTapMax = 250 * time.Millisecond

// themeHoldLeft says whether Theme is let go too late for a tap: the settings
// window was wanted, then not
func (kb *KeyboardState) themeHoldLeft() bool {
	return kb.LongPressActive && kb.CurrentKey().Label == themeKeyLabel &&
		kb.longPressAt == [2]int{kb.CursorRow, kb.CursorCol} && kb.clock().Sub(kb.LongPressStart) >= themeTapMax
}

// HoldMs is the held key's hold time: Theme's is a mode switch (the settings
// window), the others' (accent popup, lone Super) a long press. The key is the
// one the hold started on, not the cursor's: a moved cursor cancels the hold
// at the next check, and until then the wait must not take the new key's time.
func (kb *KeyboardState) HoldMs(longMs, modeMs int) int {
	key := kb.CurrentKey()
	if r, c := kb.longPressAt[0], kb.longPressAt[1]; kb.LongPressActive && r < len(kb.Layout) && c < len(kb.Layout[r]) {
		key = kb.Layout[r][c]
	}
	if key.Label == themeKeyLabel {
		return modeMs
	}
	return longMs
}

// holdSteps is how many parts the hold's clock fills in: one each 50 ms of a 2 s hold
const holdSteps = 40

// holdFills says whether a hold is long enough to show its progress: a
// shorter one is over before anyone wonders
func holdFills(thresholdMs int) bool { return thresholdMs > 1000 }

// HoldStepDue moves the clock's fill to the hold's elapsed part. Returns
// true when it changes, so each step is drawn once.
func (kb *KeyboardState) HoldStepDue(thresholdMs int) bool {
	if !kb.LongPressActive || !holdFills(thresholdMs) || kb.longPressAt != [2]int{kb.CursorRow, kb.CursorCol} {
		return false
	}
	hold := time.Duration(thresholdMs) * time.Millisecond
	step := min(holdSteps-1, int(kb.clock().Sub(kb.LongPressStart)*holdSteps/hold))
	if step == kb.HoldStep {
		return false
	}
	kb.HoldStep = step
	return true
}

// NextHoldStep is when the fill moves on
func (kb *KeyboardState) NextHoldStep(thresholdMs int) time.Time {
	hold := time.Duration(thresholdMs) * time.Millisecond
	return kb.LongPressStart.Add(time.Duration(kb.HoldStep+1) * hold / holdSteps)
}

// HoldFill is the cursor key's clock fill, in steps: 0 unless it is being held
func (kb *KeyboardState) HoldFill() int {
	if kb.LongPressActive && kb.longPressAt == [2]int{kb.CursorRow, kb.CursorCol} {
		return kb.HoldStep
	}
	return 0
}

// ShiftLabelOf is what a key shows for Shift: none for the mouse speed on Up
// and Down while the mouse is off
func (kb *KeyboardState) ShiftLabelOf(key KeyDef) string {
	if kb.MouseOff && (key.Code == KEY_UP || key.Code == KEY_DOWN) {
		return ""
	}
	return key.ShiftLabel
}

// CornerLabel is the Shift mark in a key's top right corner. Letters get none
// (Shift for capitals needs no hint), and neither does a key Shift already changed.
func (kb *KeyboardState) CornerLabel(key KeyDef) string {
	if key.IsModifier || isLetter(key) || kb.Shifted(key) {
		return ""
	}
	return kb.ShiftLabelOf(key)
}

// mouseSpeedKey: Up and Down change the mouse speed with Shift, while the mouse is on
func (kb *KeyboardState) mouseSpeedKey(key KeyDef) bool {
	return !kb.MouseOff && (key.Code == KEY_UP || key.Code == KEY_DOWN)
}

func (kb *KeyboardState) CheckLongPress(thresholdMs int) bool {
	if !kb.LongPressActive {
		return false
	}
	key := kb.CurrentKey()
	// Off the key, or Shift let go on a vowel: the key shows no hold now
	if kb.longPressAt != [2]int{kb.CursorRow, kb.CursorCol} || !kb.HasHold(key) {
		kb.CancelLongPress()
		return false
	}
	if kb.clock().Sub(kb.LongPressStart).Milliseconds() >= int64(thresholdMs) {
		if key.ModifierType == "meta" {
			// Super is sent alone. The release must not arm it.
			kb.CancelLongPress()
			kb.MetaActive = false
			kb.SkipPress = true
			kb.LoneSuper = true
			return true
		}
		if key.Label == themeKeyLabel {
			// The release must not change the theme; armed modifiers are used up as by a tap
			kb.CancelLongPress()
			kb.SkipPress = true
			kb.OpenSettings = true
			if !kb.ShiftHeld {
				kb.ShiftActive = false
			}
			kb.clearArmed()
			return true
		}
		if len(key.Accents) > 0 {
			kb.AccentPopup = &AccentPopupState{Accents: key.Accents, Selected: 0}
			kb.CancelLongPress()
			return true
		}
	}
	return false
}

func (kb *KeyboardState) CloseAccentPopup() {
	kb.AccentPopup = nil
	kb.CancelLongPress()
}

// KeyHint is the status bar hint for the cursor's key: its hold, with a
// clock, and a Shift action no label shows. Other keys show how to close and
// how to reach mouse mode; nil with the accent popup open. A close button held
// for the mode switch shows its own clock instead.
func (kb *KeyboardState) KeyHint() []HintItem {
	if kb.ModeHold && len(kb.CloseHint) > 0 {
		it := kb.CloseHint[0]
		it.Clock, it.Fill, it.Label = true, kb.ModeFill, "Mouse Mode"
		if kb.MouseMode {
			it.Label = "Keyboard"
		}
		return []HintItem{it}
	}
	if kb.AccentPopup != nil {
		return nil
	}
	if h := kb.cursorHint(); h != nil {
		return h
	}
	return kb.IdleHint
}

// cursorHint is the hint of the cursor's key alone
func (kb *KeyboardState) cursorHint() []HintItem {
	key := kb.CurrentKey()
	if len(kb.SuperHint) == 0 {
		return nil
	}
	shift := func(label string) []HintItem {
		it := kb.SuperHint[0]
		it.Shift, it.Label = !kb.ShiftActive, label
		return []HintItem{it}
	}
	hold := func(label, short string) []HintItem {
		it := kb.SuperHint[0]
		it.Clock, it.Fill, it.Label, it.Short = true, kb.HoldFill(), label, short
		return []HintItem{it}
	}
	switch {
	case key.Label == themeKeyLabel:
		return append(shift("Previous Theme"), hold("Settings", "")...)
	case kb.mouseSpeedKey(key) && key.Code == KEY_UP:
		return shift("Mouse Speed Up")
	case kb.mouseSpeedKey(key):
		return shift("Mouse Speed Down")
	case !kb.HasHold(key):
		return nil
	case key.ModifierType == "meta":
		if kb.MetaActive {
			return nil // armed: the bar shows it
		}
		return hold("Super Alone", "")
	}
	accents := make([]string, len(key.Accents))
	for i, a := range key.Accents {
		accents[i], _ = kb.AccentText(a)
	}
	return hold(strings.Join(accents, " "), "Accents")
}

// CancelAccentPopup closes the popup without typing. The release types nothing either.
func (kb *KeyboardState) CancelAccentPopup() {
	kb.CloseAccentPopup()
	kb.SkipPress = true
}

func (kb *KeyboardState) FlashKey(code int) {
	kb.FlashCode = code
	kb.FlashUntil = time.Now().Add(150 * time.Millisecond)
}

func (kb *KeyboardState) IsFlashed(key KeyDef) bool {
	if kb.FlashCode != 0 && key.Code == kb.FlashCode {
		if time.Now().Before(kb.FlashUntil) {
			return true
		}
		kb.FlashCode = 0
	}
	return false
}

func (kb *KeyboardState) toggleModifier(key KeyDef) {
	switch key.ModifierType {
	case "shift":
		kb.ShiftActive = !kb.ShiftActive
	case "caps":
		kb.CapsActive = !kb.CapsActive
	case "ctrl":
		kb.CtrlActive = !kb.CtrlActive
	case "alt":
		kb.AltActive = !kb.AltActive
	case "altgr":
		kb.AltGrActive = !kb.AltGrActive
	case "meta":
		kb.MetaActive = !kb.MetaActive
	}
}
