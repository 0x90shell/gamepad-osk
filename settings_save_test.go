package main

import (
	"bytes"
	"errors"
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

// Use File takes the file's value for a conflict and keeps the user's other
// edits; a button conflict takes the file's whole button set
func TestUseFile(t *testing.T) {
	orig := DefaultConfig()
	cfg := orig
	cfg.Theme.Name, cfg.Theme.KeyStyle = "gruvbox", "rounded"
	disk := orig
	disk.Theme.Name, disk.Theme.Legend = "nord", !orig.Theme.Legend // legend: changed in the file only
	o2, c2 := useFile(orig, cfg, disk, fileChanges(orig, disk, cfg))
	if c2.Theme.Name != "nord" || o2.Theme.Name != "nord" || c2.Theme.KeyStyle != "rounded" || c2.Theme.Legend != orig.Theme.Legend {
		t.Errorf("theme conflict: cfg %s/%s orig %s; want nord, the other edit kept", c2.Theme.Name, c2.Theme.KeyStyle, o2.Theme.Name)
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
	o2, c2 = useFile(orig, cfg, disk, conflicts)
	if c2.Gamepad.Buttons != disk.Gamepad.Buttons || o2.Gamepad.Buttons != disk.Gamepad.Buttons {
		t.Errorf("button conflict: buttons %+v, want the file's whole set %+v", c2.Gamepad.Buttons, disk.Gamepad.Buttons)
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
