package main

// Save, its dialogs and closing with unsaved changes. No SDL here.

import (
	"errors"
	"log"
	"slices"
	"strings"
)

// save writes the changes, or asks first when the file changed them too.
// True when it wrote or had nothing to write.
func (s *settingsState) save() bool {
	if s.store == nil {
		return false
	}
	if !s.changed() {
		if s.note != restartingNote { // keep the restart's note coming
			s.note = noChangesNote
		}
		return true
	}
	if why := s.colors.unusable(&s.orig, &s.cfg); why != "" {
		s.showError(errors.New(why))
		return false
	}
	f, err := s.store.read()
	if err != nil {
		s.showError(err)
		return false
	}
	step := planSave(s.orig, f.cfg, s.cfg)
	themes := s.themeConflicts()
	if step.kind == saveConflict || len(themes) > 0 {
		lines := s.conflictLines(step.conflicts)
		for _, c := range themes {
			lines = append(lines, "Theme file: "+themeTitle(c.name))
		}
		s.dialog = &settingsDialog{kind: dialogConflict, title: conflictTitle,
			lines: lines, choices: []string{keepMineChoice, useFileChoice, backChoice}, sel: 2}
		return false
	}
	return s.write(f, step.changes)
}

// write saves the changes into f, then takes the file as written as the new
// original and restarts the keyboard on it. The config never names a theme
// with no file: new themes are written before it, deleted ones go after it
func (s *settingsState) write(f saveFile, changes []configChange) bool {
	err := s.saveThemes()
	if err == nil && len(changes) > 0 {
		err = s.store.write(f, changes)
	}
	if err != nil {
		s.showError(err)
		return false
	}
	saved := s.cfg
	if g, err := s.store.read(); err == nil {
		saved = g.cfg
	} else {
		log.Printf("Warning: reading the saved file: %v", err)
	}
	s.reset(saved, saved)
	clear(s.moved)
	err = s.deleteThemes()
	s.colors.markSaved()
	if err != nil {
		s.showError(err)
		s.dialog.title = notDeletedTitle
	} else if s.closeNext {
		s.closing = true
	}
	if s.store.keyboard() {
		s.note = restartingNote
		s.store.restart()
	} else {
		s.note = nextStartNote
	}
	return true
}

// titleNote is the line on the title's right: "Unsaved Changes" over any
// note while something is left to save
func (s *settingsState) titleNote() string {
	if s.changed() {
		return unsavedNote
	}
	return s.note
}

// restarted shows how the keyboard's restart went, unless the user has
// changed something since (then "Unsaved Changes" stays)
func (s *settingsState) restarted(note string) {
	if s.note == restartingNote {
		s.note = note
	}
}

// conflictLines name the row of each conflicting key with the file's value;
// a key no row shows differently is named as in the file
func (s *settingsState) conflictLines(conflicts []configChange) []string {
	var out []string
	for _, ch := range conflicts {
		one := s.orig
		_, _ = parseINIKeys(strings.NewReader("["+ch.section+"]\n"+ch.key+" = "+ch.value+"\n"), &one)
		line := ch.section + " " + ch.key + ": " + ch.value
		for _, r := range settingsRows(one) {
			if now := valueText(r, &one); now != valueText(r, &s.orig) {
				line = rowLabels[r.key] + ": " + now
				break
			}
		}
		if !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	return out
}

func (s *settingsState) showError(err error) {
	s.dialog = &settingsDialog{kind: dialogError, title: notSavedTitle,
		lines: []string{oneLine(err.Error())}, choices: []string{backChoice}}
}

// requestClose closes, or asks first when there is something to save
func (s *settingsState) requestClose() {
	s.closePopup(false) // the window's close button, with a popup open
	if s.noPad {
		s.closing = true // with no pad nothing could answer the question
		return
	}
	if s.dialog != nil && s.dialog.kind == dialogUnsaved {
		return
	}
	if !s.changed() {
		s.closing = true
		return
	}
	s.dialog = &settingsDialog{kind: dialogUnsaved, title: unsavedNote,
		choices: []string{saveChoice, discardChoice, backChoice}}
}

// dialogInput: left and right choose, confirm picks, back picks the last
// choice; nothing else reaches the page under the dialog
func (s *settingsState) dialogInput(in settingsInput) {
	d := s.dialog
	switch in.ctl {
	case ctlConfirm:
		s.pick(d.choices[d.sel])
	case ctlBack:
		s.pick(d.choices[len(d.choices)-1])
	case ctlNone:
		d.sel = min(max(d.sel+in.dx, 0), len(d.choices)-1)
	case ctlPrevPage, ctlNextPage, ctlSave, ctlRevert, ctlLeaveTest:
	}
}

func (s *settingsState) pick(choice string) {
	s.dialog = nil
	switch choice {
	case keepMineChoice:
		// read again: the file may have changed while the dialog was open
		if f, err := s.store.read(); err != nil {
			s.showError(err)
		} else {
			s.write(f, keepMine(s.orig, s.cfg, f.cfg))
		}
	case useFileChoice:
		if f, err := s.store.read(); err != nil {
			s.showError(err)
		} else {
			s.takeFile(f.cfg)
		}
	case saveChoice:
		saved := s.save()
		if saved && s.dialog == nil {
			s.closing = true
		}
		s.closeNext = !saved && s.dialog != nil && s.dialog.kind == dialogConflict
	case discardChoice:
		s.closing = true
	case revertChoice:
		s.revertPage()
	}
	if s.dialog == nil || s.dialog.kind != dialogConflict {
		s.closeNext = false // the close waits only on that conflict
	}
}

// keepMine is what Keep Mine writes: the user's changes, and on a button
// conflict the user's whole button set, so no action ends up on two buttons
func keepMine(orig, cfg, disk Config) []configChange {
	out := configChanges(orig, cfg)
	if !slices.ContainsFunc(fileChanges(orig, disk, cfg), func(ch configChange) bool { return ch.section == "gamepad.buttons" }) {
		return out
	}
	for _, ch := range configChanges(disk, cfg) {
		if ch.section == "gamepad.buttons" && !slices.Contains(out, ch) {
			out = append(out, ch)
		}
	}
	return out
}

// takeFile rebases the window on the file, keeping the user's changes that
// do not conflict; nothing is written
func (s *settingsState) takeFile(disk Config) {
	themes := s.themeConflicts()
	orig, cfg, taken := useFile(s.orig, s.cfg, disk, fileChanges(s.orig, disk, s.cfg))
	if taken["theme.name"] {
		s.colors.undo(s.cfg.Theme.Name)
	}
	for _, c := range themes {
		s.colors.takeFile(c, &cfg)
	}
	s.reset(orig, cfg)
	for k := range s.moved {
		if taken["gamepad.buttons."+k] {
			delete(s.moved, k)
		}
	}
	s.note = tookFileNote
}

// dialogFooter is the dialog's control hints
func dialogFooter(confirm, back string) []footerItem {
	return []footerItem{{places: []string{confirm}, text: dialogPickText}, {places: []string{back}, text: dialogBackText}}
}

// oneLine keeps an error to its first line
func oneLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}
