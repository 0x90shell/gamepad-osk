package main

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const systemText = "# the system file\n[theme]\nname = nord\n[keys]\npadding = 7\n"

// The save file is read once; when it does not exist the load file stands
// in, then the defaults. Nothing is created by reading.
func TestReadSaveFile(t *testing.T) {
	user, dir := isolateConfig(t)
	system := filepath.Join(dir, "system")
	if err := os.WriteFile(system, []byte(systemText), 0o600); err != nil {
		t.Fatal(err)
	}

	f, err := readSaveFile(user, system)
	if err != nil || !f.created || string(f.data) != systemText || f.cfg.Theme.Name != "nord" || f.cfg.Keys.Padding != 7 {
		t.Errorf("no user file: %v created %v cfg %s/%d, want the system file's text", err, f.created, f.cfg.Theme.Name, f.cfg.Keys.Padding)
	}
	if _, err := os.Stat(user); !os.IsNotExist(err) {
		t.Errorf("reading created the user file (%v)", err)
	}

	f, _ = readSaveFile(user, "")
	if !f.created || f.cfg != DefaultConfig() {
		t.Errorf("no file at all: created %v, cfg %+v; want the defaults", f.created, f.cfg.Theme)
	}

	if err := os.MkdirAll(filepath.Dir(user), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte("[theme]\nname = gruvbox\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, _ = readSaveFile(user, system)
	if f.created || f.cfg.Theme.Name != "gruvbox" || f.path != user {
		t.Errorf("user file there: created %v theme %q path %q, want it, not the system file", f.created, f.cfg.Theme.Name, f.path)
	}
}

// A first Save into a missing user file keeps the system file's settings,
// and never writes the system file
func TestSaveValuesToFromSystemFile(t *testing.T) {
	user, dir := isolateConfig(t)
	system := filepath.Join(dir, "system")
	if err := os.WriteFile(system, []byte(systemText), 0o600); err != nil {
		t.Fatal(err)
	}
	// the window's sources when the keyboard says it loaded the system file
	src := chooseSources(map[string]string{"load": system, "save": user}, "", "")
	f, err := readSaveFile(src.save, src.load)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveValuesTo(f, []configChange{{"theme", "key_style", "rounded"}}, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(user) //nolint:gosec // G304: the test's file
	if err != nil {
		t.Fatal(err)
	}
	c := parseINIBytes(got)
	if c.Theme.Name != "nord" || c.Keys.Padding != 7 || c.Theme.KeyStyle != "rounded" || !strings.HasPrefix(string(got), "# the system file") {
		t.Errorf("user file after the first save:\n%s\nwant the system file's lines and the change", got)
	}
	if b, _ := os.ReadFile(system); string(b) != systemText { //nolint:gosec // G304: the test's file
		t.Errorf("the system file changed:\n%s", b)
	}
}

// One write, through writeConfig; none when the change is refused; no folder
// made for a file that is not the user config
func TestSaveValuesToWrites(t *testing.T) {
	user, dir := isolateConfig(t)
	writes := 0
	orig := writeConfig
	writeConfig = func(path string, data []byte) error { writes++; return orig(path, data) }
	t.Cleanup(func() { writeConfig = orig })

	f, _ := readSaveFile(user, "")
	if err := saveValuesTo(f, []configChange{{"theme", "name", "nord"}, {"theme", "legend", "true"}}, true); err != nil || writes != 1 {
		t.Errorf("two keys: err %v, %d writes; want one", err, writes)
	}
	f, _ = readSaveFile(user, "")
	before, _ := os.ReadFile(user) //nolint:gosec // G304: the test's file
	writes = 0
	err := saveValuesTo(f, []configChange{{"gamepad", "deadzone", "0.99"}}, true)
	after, _ := os.ReadFile(user) //nolint:gosec // G304: the test's file
	if err == nil || !strings.Contains(err.Error(), "deadzone") || writes != 0 || !bytes.Equal(before, after) {
		t.Errorf("a change that breaks a rule: err %v, %d writes, file changed %v; want refused, none", err, writes, !bytes.Equal(before, after))
	}

	other := filepath.Join(dir, "missing", "osk.ini")
	f, _ = readSaveFile(other, "")
	if err := saveValuesTo(f, []configChange{{"theme", "name", "nord"}}, false); err == nil {
		t.Error("saved into a folder that does not exist: want an error, no folder made")
	}
	if _, err := os.Stat(filepath.Dir(other)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("made the folder of a --config file (%v)", err)
	}
}

// The keyboard's first-run copy of the system file becomes its config file:
// saves and the settings window then use the user file, not the system one
func TestFirstRunCopyMovesSource(t *testing.T) {
	user, dir := isolateConfig(t)
	if err := os.WriteFile(filepath.Join(dir, "system"), []byte(systemText), 0o600); err != nil {
		t.Fatal(err)
	}
	LoadConfig("")
	if configSource.Path != user || configSource.FromFlag {
		t.Errorf("after the copy: source %q (flag %v), want the user file %q", configSource.Path, configSource.FromFlag, user)
	}
}

// Use File rebases on the file: the file's value for a conflict, the file's
// other changes too, and the user's other edits kept; a button conflict takes
// the file's whole button set
func TestUseFile(t *testing.T) {
	orig := DefaultConfig()
	cfg := orig
	cfg.Theme.Name, cfg.Theme.KeyStyle = "gruvbox", "rounded"
	disk := orig
	disk.Theme.Name, disk.Theme.Legend = "nord", !orig.Theme.Legend // legend: changed in the file only
	o2, c2, taken := useFile(orig, cfg, disk, fileChanges(orig, disk, cfg))
	if c2.Theme.Name != "nord" || o2.Theme.Name != "nord" || c2.Theme.KeyStyle != "rounded" {
		t.Errorf("theme conflict: cfg %s/%s orig %s; want nord, the other edit kept", c2.Theme.Name, c2.Theme.KeyStyle, o2.Theme.Name)
	}
	if o2 != disk || c2.Theme.Legend != disk.Theme.Legend {
		t.Errorf("Use File: orig is not the file, or the file's legend change was not taken (%v)", c2.Theme.Legend)
	}
	if !taken["theme.name"] || taken["theme.key_style"] {
		t.Errorf("taken %v, want theme.name only", taken)
	}
	if ch := configChanges(o2, c2); len(ch) != 1 || ch[0].key != "key_style" {
		t.Errorf("after Use File, Save would write %v; want key_style only", ch)
	}

	// the user swapped press and close; the file swapped press and backspace
	cfg = orig
	cfg.Gamepad.Buttons.Press, cfg.Gamepad.Buttons.Close = orig.Gamepad.Buttons.Close, orig.Gamepad.Buttons.Press
	disk = orig
	disk.Gamepad.Buttons.Press, disk.Gamepad.Buttons.Backspace = orig.Gamepad.Buttons.Backspace, orig.Gamepad.Buttons.Press
	conflicts := fileChanges(orig, disk, cfg)
	if len(conflicts) == 0 {
		t.Fatal("no conflict on press: the test sets it up wrong")
	}
	o2, c2, taken = useFile(orig, cfg, disk, conflicts)
	if c2.Gamepad.Buttons != disk.Gamepad.Buttons || o2.Gamepad.Buttons != disk.Gamepad.Buttons {
		t.Errorf("button conflict: buttons %+v, want the file's whole set %+v", c2.Gamepad.Buttons, disk.Gamepad.Buttons)
	}
	if !taken["gamepad.buttons.close"] {
		t.Errorf("taken %v, want every button key", taken)
	}
}

// A save path that cannot be read stops the read; a missing one does not
func TestReadSaveFileError(t *testing.T) {
	_, dir := isolateConfig(t)
	if _, err := readSaveFile(dir, ""); err == nil {
		t.Error("a folder at the save path: no error")
	}
}

// With no keyboard to ask, the window reads the file the keyboard would:
// the system file when there is no user file, so a first Save keeps it
func TestConfigFileSearch(t *testing.T) {
	user, dir := isolateConfig(t)
	if got := configFile(); got != "" {
		t.Errorf("no files: %q, want none", got)
	}
	system := filepath.Join(dir, "system")
	if err := os.WriteFile(system, []byte(systemText), 0o600); err != nil {
		t.Fatal(err)
	}
	src := chooseSources(nil, "", "")
	if got := configFile(); got != system || src.save != user {
		t.Errorf("system file only: load %q save %q, want %q and the user file", got, src.save, system)
	}
	if _, err := os.Stat(user); !os.IsNotExist(err) {
		t.Errorf("the search created the user file (%v)", err)
	}
	if err := os.MkdirAll(filepath.Dir(user), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte("[theme]\nname = nord\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := configFile(); got != user {
		t.Errorf("both files: %q, want the user file", got)
	}
}

// The old bottom_margin still sets margin when the window reads the file
func TestReadSaveFileBottomMargin(t *testing.T) {
	user, _ := isolateConfig(t)
	if err := os.MkdirAll(filepath.Dir(user), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte("[window]\nbottom_margin = 30\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, _ := readSaveFile(user, ""); f.cfg.Window.Margin != 30 {
		t.Errorf("bottom_margin 30: margin %d", f.cfg.Window.Margin)
	}
}

// fakeStore is a save file in memory: a write applies the changes to it
type fakeStore struct {
	file              saveFile
	readErr, writeErr error
	reloadErr         error // a read after a good write fails
	writes            int
	wroteOn           []byte // the base text of the last write
	kb                bool
	restarts          int
	themes            map[string]customTheme // the theme files
	themeErr          error
	log               []string // the writes in order
}

func newFakeStore(cfg Config) *fakeStore {
	return &fakeStore{file: saveFile{path: "/fake/config", data: []byte("# mine\n"), cfg: cfg}, themes: map[string]customTheme{}}
}

func (f *fakeStore) read() (saveFile, error) {
	if f.readErr != nil {
		return saveFile{}, f.readErr
	}
	if f.writes > 0 && f.reloadErr != nil {
		return saveFile{}, f.reloadErr
	}
	return f.file, nil
}

func (f *fakeStore) write(sf saveFile, changes []configChange) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.log = append(f.log, "config")
	f.writes++
	f.wroteOn = sf.data
	var b strings.Builder
	for _, ch := range changes {
		b.WriteString("[" + ch.section + "]\n" + ch.key + " = " + ch.value + "\n")
	}
	_, _ = parseINIKeys(strings.NewReader(b.String()), &f.file.cfg)
	return nil
}

func (f *fakeStore) keyboard() bool { return f.kb }
func (f *fakeStore) restart()       { f.restarts++ }

func (f *fakeStore) readTheme(name string) (customTheme, error) {
	if ct, ok := f.themes[name]; ok {
		if ct.base == "" {
			return ct, errors.New("broken")
		}
		return ct, nil
	}
	return customTheme{}, fs.ErrNotExist
}

func (f *fakeStore) writeTheme(name string, ct customTheme) error {
	if f.themeErr != nil {
		return f.themeErr
	}
	f.log = append(f.log, "write "+name)
	f.themes[name] = ct.clone()
	return nil
}

func (f *fakeStore) removeTheme(name string) error {
	if f.themeErr != nil {
		return f.themeErr
	}
	f.log = append(f.log, "remove "+name)
	delete(f.themes, name)
	return nil
}

func savingState(t *testing.T) (*settingsState, *fakeStore) {
	t.Helper()
	st := newFakeStore(DefaultConfig())
	s := newSettingsState(st.file.cfg)
	s.store = st
	return s, st
}

func TestPlanSave(t *testing.T) {
	orig := DefaultConfig()
	themed := orig
	themed.Theme.Name = "nord"
	other := orig
	other.Theme.Name = "gruvbox"
	legend := orig
	legend.Theme.Legend = !orig.Theme.Legend
	both := legend
	both.Theme.Name = "nord"
	for _, c := range []struct {
		name      string
		disk, cfg Config
		want      saveKind
	}{
		{"no change", orig, orig, saveNothing},
		{"no change, the file changed", legend, orig, saveNothing},
		{"change", orig, themed, saveWrite},
		{"conflict on the changed key", other, themed, saveConflict},
		{"the file changed another key", legend, themed, saveWrite},
		{"the file has the user's value", themed, themed, saveWrite},
		{"both", both, themed, saveWrite},
	} {
		got := planSave(orig, c.disk, c.cfg)
		if got.kind != c.want {
			t.Errorf("%s: kind %d, want %d", c.name, got.kind, c.want)
		}
		if c.want == saveConflict && (len(got.conflicts) != 1 || got.conflicts[0].value != "gruvbox") {
			t.Errorf("%s: conflicts %v, want theme with the file's gruvbox", c.name, got.conflicts)
		}
		if c.want == saveWrite && (len(got.changes) != 1 || got.changes[0].key != "name") {
			t.Errorf("%s: changes %v, want theme name only", c.name, got.changes)
		}
	}
}

// Save writes the changes once, takes the file as the new original, clears
// the Moved tags and restarts the keyboard only when one reads the file
func TestSettingsSave(t *testing.T) {
	s, st := savingState(t)
	s.control(ctlSave, false)
	if st.writes != 0 || s.note != noChangesNote {
		t.Fatalf("no change: %d writes, note %q", st.writes, s.note)
	}
	s.cfg.Theme.Name = "nord"
	s.moved["close"] = true
	s.control(ctlSave, false)
	if st.writes != 1 || s.orig.Theme.Name != "nord" || s.changed() || len(s.moved) != 0 {
		t.Errorf("save: %d writes, orig %s, changed %v, moved %v", st.writes, s.orig.Theme.Name, s.changed(), s.moved)
	}
	if s.note != nextStartNote || st.restarts != 0 {
		t.Errorf("no keyboard: note %q, %d restarts", s.note, st.restarts)
	}
	s.control(ctlSave, false) // reloaded: nothing left to write
	if st.writes != 1 || s.note != noChangesNote {
		t.Errorf("second save: %d writes, note %q", st.writes, s.note)
	}

	st.kb = true
	s.cfg.Theme.KeyStyle = "rounded"
	s.control(ctlSave, false)
	if st.writes != 2 || st.restarts != 1 || s.note != restartingNote {
		t.Errorf("with a keyboard: %d writes, %d restarts, note %q", st.writes, st.restarts, s.note)
	}
	s.control(ctlSave, false) // nothing to save while restarting: the restart's note still comes
	s.restarted(savedNote)
	if s.note != savedNote {
		t.Errorf("restart done: note %q", s.note)
	}

	// a change while the keyboard restarts: its note does not hide the change
	s.cfg.Theme.KeyStyle = "square"
	s.control(ctlSave, false)
	s.navigate(1, 0, false, false)
	s.restarted(notBackNote)
	if s.note != "" || !s.changed() {
		t.Errorf("late note: %q, want none (the title shows Unsaved Changes)", s.note)
	}
}

// The file is read again after a Save: rows built from it keep a custom value
func TestSettingsSaveReloads(t *testing.T) {
	s, st := savingState(t)
	s.page, s.focus[pagePad] = pagePad, 2
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.KeyStyle = "rounded" // the file had another change too
	s.control(ctlSave, false)
	if s.orig.Theme.KeyStyle != "rounded" || s.cfg.Theme.KeyStyle != "rounded" {
		t.Errorf("after Save: key style %s/%s, want the file's rounded", s.orig.Theme.KeyStyle, s.cfg.Theme.KeyStyle)
	}
	if s.page != pagePad || s.focus[pagePad] != 2 {
		t.Errorf("after Save: page %d focus %d, want kept", s.page, s.focus[pagePad])
	}
}

// Read and write errors open the error dialog with Back only; nothing is
// written. A failed read after a good write is not an error.
func TestSettingsSaveErrors(t *testing.T) {
	s, st := savingState(t)
	st.readErr = errors.New("cannot read\nsecond line")
	s.cfg.Theme.Name = "nord"
	s.control(ctlSave, false)
	if s.dialog == nil || s.dialog.kind != dialogError || len(s.dialog.choices) != 1 || s.dialog.lines[0] != "cannot read" {
		t.Fatalf("read error: dialog %+v", s.dialog)
	}
	s.apply(settingsInput{ctl: ctlConfirm})
	if s.dialog != nil || st.writes != 0 || !s.changed() {
		t.Errorf("after Back: dialog %+v, %d writes", s.dialog, st.writes)
	}
	st.readErr, st.writeErr = nil, errors.New("read-only file")
	s.control(ctlSave, false)
	if s.dialog == nil || s.dialog.kind != dialogError || !s.changed() {
		t.Errorf("write error: dialog %+v", s.dialog)
	}
	s.apply(settingsInput{ctl: ctlBack})
	st.writeErr, st.reloadErr = nil, errors.New("gone")
	s.control(ctlSave, false)
	if s.dialog != nil || st.writes != 1 || s.changed() || s.note != nextStartNote {
		t.Errorf("reload error: dialog %+v, %d writes, changed %v, note %q", s.dialog, st.writes, s.changed(), s.note)
	}
}

// A conflict asks, with Back chosen; Keep Mine writes on the file as read
// again; Use File writes nothing and takes the file's value
func TestSettingsConflict(t *testing.T) {
	s, st := savingState(t)
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.Name = "gruvbox"
	s.control(ctlSave, false)
	d := s.dialog
	if d == nil || d.kind != dialogConflict || d.sel != 2 || len(d.lines) != 1 || !strings.Contains(d.lines[0], "Gruvbox") {
		t.Fatalf("conflict: dialog %+v", d)
	}
	s.apply(settingsInput{ctl: ctlConfirm}) // Back
	if s.dialog != nil || st.writes != 0 || s.cfg.Theme.Name != "nord" {
		t.Fatalf("Back: dialog %+v, %d writes, theme %s", s.dialog, st.writes, s.cfg.Theme.Name)
	}

	s.control(ctlSave, false)
	s.apply(settingsInput{dx: -1})
	s.apply(settingsInput{dx: -1})
	s.apply(settingsInput{dx: -1}) // clamped at Keep Mine
	st.file.data = []byte("# edited while asking\n")
	s.apply(settingsInput{ctl: ctlConfirm})
	if st.writes != 1 || st.file.cfg.Theme.Name != "nord" || string(st.wroteOn) != "# edited while asking\n" {
		t.Errorf("Keep Mine: %d writes, file theme %s, base %q", st.writes, st.file.cfg.Theme.Name, st.wroteOn)
	}

	s.cfg.Theme.Name, s.cfg.Theme.KeyStyle = "dracula", "rounded"
	st.file.cfg.Theme.Name = "gruvbox"
	s.control(ctlSave, false)
	s.apply(settingsInput{dx: -1}) // Use File
	s.apply(settingsInput{ctl: ctlConfirm})
	if st.writes != 1 || s.cfg.Theme.Name != "gruvbox" || s.cfg.Theme.KeyStyle != "rounded" || s.note != tookFileNote {
		t.Errorf("Use File: %d writes, theme %s, key style %s, note %q", st.writes, s.cfg.Theme.Name, s.cfg.Theme.KeyStyle, s.note)
	}
	if ch := configChanges(s.orig, s.cfg); len(ch) != 1 || ch[0].key != "key_style" {
		t.Errorf("after Use File, Save would write %v", ch)
	}
	// the window wears the file's theme, not the unsaved key style
	if l := windowLook(s.orig); l.theme != "gruvbox" || l.round {
		t.Errorf("after Use File: window look %+v, want gruvbox and the file's key style", l)
	}
	if s.titleNote() != unsavedNote {
		t.Errorf("after Use File with an edit left: title %q, want Unsaved Changes", s.titleNote())
	}
	s.cfg.Theme.KeyStyle = s.orig.Theme.KeyStyle
	if s.titleNote() != tookFileNote {
		t.Errorf("nothing left to save: title %q", s.titleNote())
	}

	// the file unreadable when Keep Mine or Use File reads it again: the error, nothing written
	for _, left := range []int{2, 1} {
		s.cfg.Theme.Name = "nord"
		st.file.cfg.Theme.Name = "tokyo_night"
		st.readErr = nil
		s.control(ctlSave, false)
		st.readErr = errors.New("gone")
		for range left {
			s.apply(settingsInput{dx: -1})
		}
		s.apply(settingsInput{ctl: ctlConfirm})
		if s.dialog == nil || s.dialog.kind != dialogError || st.writes != 1 {
			t.Errorf("read error on choice %d: dialog %+v, %d writes", 2-left, s.dialog, st.writes)
		}
		s.apply(settingsInput{ctl: ctlBack})
	}
}

// A conflict the rows show the same (0.704 and 0.70 are both 70 %) still
// names the key
func TestConflictLinesRawValue(t *testing.T) {
	s, st := savingState(t)
	s.cfg.Window.Opacity = 0.75
	s.orig.Window.Opacity, st.file.cfg.Window.Opacity = 0.7, 0.704
	s.reset(s.orig, s.cfg)
	s.control(ctlSave, false)
	if s.dialog == nil || len(s.dialog.lines) != 1 || !strings.Contains(s.dialog.lines[0], "0.704") {
		t.Errorf("dialog %+v, want one line with the file's 0.704", s.dialog)
	}
}

// Keep Mine on a button conflict writes the user's whole button set: no
// action left on two buttons
func TestKeepMineButtons(t *testing.T) {
	orig := DefaultConfig()
	cfg, disk := orig, orig
	cfg.Gamepad.Buttons.Press, cfg.Gamepad.Buttons.Close = orig.Gamepad.Buttons.Close, orig.Gamepad.Buttons.Press
	disk.Gamepad.Buttons.Press, disk.Gamepad.Buttons.Backspace = orig.Gamepad.Buttons.Backspace, orig.Gamepad.Buttons.Press
	got := disk
	var b strings.Builder
	for _, ch := range keepMine(orig, cfg, disk) {
		b.WriteString("[" + ch.section + "]\n" + ch.key + " = " + ch.value + "\n")
	}
	_, _ = parseINIKeys(strings.NewReader(b.String()), &got)
	if got.Gamepad.Buttons != cfg.Gamepad.Buttons {
		t.Errorf("Keep Mine buttons %+v, want the user's %+v", got.Gamepad.Buttons, cfg.Gamepad.Buttons)
	}
	theme := orig
	theme.Theme.Name = "nord"
	if ch := keepMine(orig, theme, disk); len(ch) != 1 {
		t.Errorf("no button conflict: %v, want the theme only", ch)
	}
}

// Use File drops the Moved tags on the buttons it took, and only then
func TestSettingsUseFileMovedTags(t *testing.T) {
	for _, buttonConflict := range []bool{false, true} {
		s, st := savingState(t)
		b := &s.cfg.Gamepad.Buttons
		b.Press, b.Close = b.Close, b.Press
		s.moved["press"], s.moved["close"] = true, true
		s.cfg.Theme.Name = "nord"
		st.file.cfg.Theme.Name = "gruvbox"
		if buttonConflict {
			fb := &st.file.cfg.Gamepad.Buttons
			fb.Press, fb.Backspace = fb.Backspace, fb.Press
		}
		s.control(ctlSave, false)
		s.apply(settingsInput{dx: -1})
		s.apply(settingsInput{ctl: ctlConfirm})
		if kept := s.moved["press"] && s.moved["close"]; kept == buttonConflict {
			t.Errorf("button conflict %v: moved %v", buttonConflict, s.moved)
		}
	}
}

// While a dialog is open nothing reaches the page under it
func TestSettingsDialogSwallows(t *testing.T) {
	s, st := savingState(t)
	s.cfg.Theme.Name = "nord"
	s.requestClose()
	page, focus, cfg := s.page, s.focus[s.page], s.cfg
	for _, in := range []settingsInput{{ctl: ctlNextPage}, {ctl: ctlPrevPage}, {ctl: ctlSave}, {dy: 1}, {dx: 1, fine: true}} {
		s.apply(in)
	}
	if s.page != page || s.focus[page] != focus || s.cfg != cfg || st.writes != 0 || s.dialog == nil {
		t.Errorf("under the dialog: page %d focus %d, %d writes, dialog %v", s.page, s.focus[page], st.writes, s.dialog != nil)
	}
	if s.dialog.sel != 1 {
		t.Errorf("right: sel %d, want 1", s.dialog.sel)
	}
}

// Back and the close button close at once with nothing to save, else ask:
// Save writes and closes, Discard closes, Back stays
func TestSettingsCloseAsks(t *testing.T) {
	s, _ := savingState(t)
	s.requestClose()
	if !s.closing || s.dialog != nil {
		t.Fatal("no changes: not closed at once")
	}

	s, st := savingState(t)
	s.cfg.Theme.Name = "nord"
	s.apply(settingsInput{ctl: ctlBack})
	if s.closing || s.dialog == nil || s.dialog.kind != dialogUnsaved || s.dialog.sel != 0 {
		t.Fatalf("changes: closing %v, dialog %+v", s.closing, s.dialog)
	}
	s.dialog.sel = 1
	s.requestClose() // the close button again: the same dialog
	if s.dialog == nil || s.dialog.sel != 1 {
		t.Errorf("close again: dialog %+v, want kept", s.dialog)
	}
	s.apply(settingsInput{ctl: ctlBack}) // Back
	if s.closing || s.dialog != nil {
		t.Errorf("Back: closing %v", s.closing)
	}
	s.apply(settingsInput{ctl: ctlBack})
	s.apply(settingsInput{dx: 1})
	s.apply(settingsInput{ctl: ctlConfirm}) // Discard
	if !s.closing || st.writes != 0 {
		t.Errorf("Discard: closing %v, %d writes", s.closing, st.writes)
	}

	// Save then close, in one batch: the confirm goes to the dialog
	s, st = savingState(t)
	s.cfg.Theme.Name = "nord"
	for _, in := range []settingsInput{{ctl: ctlBack}, {ctl: ctlConfirm}} {
		s.apply(in)
	}
	if !s.closing || st.writes != 1 {
		t.Errorf("Save: closing %v, %d writes", s.closing, st.writes)
	}

	// Save that meets a conflict stays open on the conflict
	s, st = savingState(t)
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.Name = "gruvbox"
	s.requestClose()
	s.apply(settingsInput{ctl: ctlConfirm})
	if s.closing || s.dialog == nil || s.dialog.kind != dialogConflict || st.writes != 0 {
		t.Errorf("Save on a conflict: closing %v, dialog %+v, %d writes", s.closing, s.dialog, st.writes)
	}
	s.dialog.sel = 0 // Keep Mine: written, then the close goes on
	s.apply(settingsInput{ctl: ctlConfirm})
	if !s.closing || st.writes != 1 {
		t.Errorf("Save, conflict, Keep Mine: closing %v, %d writes", s.closing, st.writes)
	}
	// Back on that conflict drops the close: a later Save stays open
	s, st = savingState(t)
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.Name = "gruvbox"
	s.requestClose()
	s.apply(settingsInput{ctl: ctlConfirm})
	s.apply(settingsInput{ctl: ctlBack})
	s.control(ctlSave, false)
	s.dialog.sel = 0
	s.apply(settingsInput{ctl: ctlConfirm})
	if s.closing || st.writes != 1 {
		t.Errorf("Back, then Save, Keep Mine: closing %v, %d writes", s.closing, st.writes)
	}
	s.cfg.Theme.Name = "dracula"
	st.file.cfg.Theme.Name = "gruvbox"
	s.control(ctlSave, false)
	s.requestClose() // the close button over the conflict: asks about unsaved changes
	if s.dialog == nil || s.dialog.kind != dialogUnsaved {
		t.Errorf("close over a conflict: dialog %+v", s.dialog)
	}
	// Save then confirm in one batch: Back is chosen on a conflict
	s, st = savingState(t)
	s.cfg.Theme.Name = "nord"
	st.file.cfg.Theme.Name = "gruvbox"
	for _, in := range []settingsInput{{ctl: ctlSave}, {ctl: ctlConfirm}} {
		s.apply(in)
	}
	if st.writes != 0 || s.dialog != nil {
		t.Errorf("Start, confirm on a conflict: %d writes, dialog %v", st.writes, s.dialog != nil)
	}
}

// The window reads and writes its own save file, never the load file, and
// restarts the keyboard only when that keyboard reads the save file
func TestSettingsWindowStore(t *testing.T) {
	userPath, _ := isolateConfig(t)
	sys := filepath.Join(t.TempDir(), "system")
	if err := os.WriteFile(sys, []byte(systemText), 0o600); err != nil {
		t.Fatal(err)
	}
	info := map[string]string{"load": sys, "save": userPath}
	w := newSettingsWindow(DefaultConfig(), chooseSources(info, "", ""))
	s := newSettingsState(DefaultConfig())
	f, err := w.read()
	if err != nil {
		t.Fatal(err)
	}
	s.reset(f.cfg, f.cfg)
	s.store = w
	s.cfg.Theme.KeyStyle = "rounded"
	s.control(ctlSave, false)
	got, _ := os.ReadFile(userPath) //nolint:gosec // G304: a test temp path
	if !strings.Contains(string(got), "padding = 7") || !strings.Contains(string(got), "key_style = rounded") {
		t.Errorf("user file:\n%s\nwant the system file's keys and the change", got)
	}
	if b, _ := os.ReadFile(sys); string(b) != systemText { //nolint:gosec // G304: a test temp path
		t.Errorf("the load file changed:\n%s", b)
	}
	if s.note != nextStartNote {
		t.Errorf("no hold: note %q", s.note)
	}

	held := &keyboardHold{held: true}
	w.hold = held
	if !w.keyboard() {
		t.Error("held, same file: no restart")
	}
	w.hold = &keyboardHold{restartOn: make(chan struct{})} // between two holds, restarting
	if !w.keyboard() {
		t.Error("a Save during a restart (nothing held yet): no restart")
	}
	w2 := newSettingsWindow(DefaultConfig(), chooseSources(info, filepath.Join(t.TempDir(), "other"), ""))
	w2.hold = held
	if w2.keyboard() {
		t.Error("--config names another file: the keyboard would restart on a file it does not read")
	}
}

// The window logs each new note and dialog once, for other tools to read
func TestLogSettingsChange(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	old := Verbose
	Verbose = true
	defer func() { Verbose = old }()
	s, _ := savingState(t)
	note, dialog := logSettingsChange(s, "", "none")
	s.cfg.Theme.Name = "nord"
	s.requestClose()
	note, dialog = logSettingsChange(s, note, dialog)
	note, dialog = logSettingsChange(s, note, dialog) // nothing new: no line
	s.apply(settingsInput{ctl: ctlConfirm})           // Save
	_, _ = logSettingsChange(s, note, dialog)
	want := "Settings dialog: Unsaved Changes\n" + "Settings note: " + nextStartNote + "\n" + "Settings dialog: none\n"
	var got strings.Builder
	for line := range strings.Lines(buf.String()) {
		_, after, _ := strings.Cut(line, "[DEBUG] ")
		got.WriteString(after)
	}
	if got.String() != want {
		t.Errorf("logged:\n%s\nwant:\n%s", got.String(), want)
	}
}

// The window's look follows the saved config: an edit alone leaves it, a
// Save of the theme, shadow or key style moves it
func TestWindowLookFollowsSave(t *testing.T) {
	s, _ := savingState(t)
	before := windowLook(s.orig)
	s.cfg.Theme.Name, s.cfg.Theme.KeyShadow, s.cfg.Theme.KeyStyle = "nord", !s.cfg.Theme.KeyShadow, "rounded"
	if windowLook(s.orig) != before {
		t.Fatal("an unsaved edit changed the window's look")
	}
	s.control(ctlSave, false)
	want := settingsLook{theme: "nord", shadow: !before.shadow, round: true}
	if got := windowLook(s.orig); got != want {
		t.Errorf("after Save: look %+v, want %+v", got, want)
	}
}
