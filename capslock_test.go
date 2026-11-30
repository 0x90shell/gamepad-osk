package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// U99: the keyboards with a Caps Lock light are found in /proc/bus/input/devices;
// pads, mice and our own keyboard (no lights) are not.
func TestCapsLockKeyboards(t *testing.T) {
	data := `I: Bus=0003 Vendor=046d Product=c52b Version=0111
N: Name="Logitech USB Receiver"
H: Handlers=sysrq kbd leds event4
B: EV=120013
B: KEY=1000000000007 ff9f207ac14057ff febeffdfffefffff fffffffffffffffe
B: LED=1f

I: Bus=0003 Vendor=045e Product=028e Version=0114
N: Name="Microsoft X-Box 360 pad"
H: Handlers=event7 js0
B: EV=20000b

I: Bus=0003 Vendor=1234 Product=5678 Version=0001
N: Name="gamepad-osk"
H: Handlers=sysrq kbd event9 mouse2
B: EV=7

N: Name="Caps light only"
H: Handlers=kbd leds event11
B: LED=2

N: Name="Num light only"
H: Handlers=kbd leds event12
B: LED=1
`
	if got, want := capsLockKeyboards(data), []string{"event4", "event11"}; !slices.Equal(got, want) {
		t.Errorf("capsLockKeyboards = %v, want %v", got, want)
	}
	if got := capsLockKeyboards(""); len(got) != 0 {
		t.Errorf("empty file: %v", got)
	}
}

// U100: hasBit reads the lowest word last, as the kernel prints the bitmap.
func TestHasBit(t *testing.T) {
	cases := []struct {
		bitmap string
		n      int
		want   bool
	}{
		{"2", 1, true},
		{"1", 1, false},
		{"7", 0, true},
		{"", 1, false},
		{"zz", 1, false},
		{"1 0", 64, true},  // second word from the right on 64-bit
		{"1 0", 1, false},  // the low word is 0
		{"0 2", 1, true},   // bit 1 of the low word
		{"2", 64, false},   // past the words given
		{"0 0 4", 2, true}, // three words: the last one is bits 0-63
	}
	for _, c := range cases {
		if got := hasBit(c.bitmap, c.n); got != c.want {
			t.Errorf("hasBit(%q, %d) = %v, want %v", c.bitmap, c.n, got, c.want)
		}
	}
}

// U101: the case rule from the decision table, plus the shortcut rows: with the
// keyboard's Caps Lock on a plain letter goes out with Shift flipped, so
// (Shift xor app Caps xor lock) decides it; Ctrl, Alt or Super send it as is.
func TestKeyboardLockCaseTable(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	names := keyNames()
	for _, c := range []struct {
		state int
		lock  bool
		want  string
	}{
		{0, false, "+q -q"},
		{0, true, "+Shift +q -q -Shift"},             // shows q
		{1, true, "+q -q"},                           // Shift: shows Q
		{3, true, "+q -q"},                           // app Caps: shows Q
		{4, true, "+Shift +q -q -Shift"},             // Caps and Shift: shows q
		{5, true, "+Ctrl +q -q -Ctrl"},               // Ctrl+Q unchanged
		{6, true, "+Alt +q -q -Alt"},                 // Alt+Q
		{7, true, "+Super +q -q -Super"},             // Super+Q
		{9, true, "+Shift +Ctrl +q -q -Shift -Ctrl"}, // Ctrl+Shift+Q unchanged
	} {
		row := comboRowLock(t, names, c.state, "q", c.lock)
		got := strings.TrimSpace(strings.SplitN(strings.SplitN(row, " | ", 2)[0], " q ", 2)[1])
		if got != c.want {
			t.Errorf("q in state %s, lock %v: sent %q, want %q", comboStates[c.state].name, c.lock, got, c.want)
		}
	}
}

// U102: with the lock on, every key in every armed state sends what it sends
// with the lock off, except a plain letter, which gains or loses Shift. What
// stays armed afterwards never changes.
func TestKeyboardLockMatrix(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	names := keyNames()
	keys := append(slices.Clone(comboKeys), "z", "m")
	for _, label := range keys {
		for st, s := range comboStates {
			off := comboRowLock(t, names, st, label, false)
			on := comboRowLock(t, names, st, label, true)
			want := off
			if len(label) == 1 && label[0] >= 'a' && label[0] <= 'z' && !s.ctrl && !s.alt && !s.meta {
				plain, shifted := " +"+label+" -"+label+" ", " +Shift +"+label+" -"+label+" -Shift "
				if strings.Contains(off, shifted) {
					want = strings.Replace(off, shifted, plain, 1)
				} else {
					want = strings.Replace(off, plain, shifted, 1)
				}
				if want == off {
					t.Fatalf("%s in %s: no letter press in %q", label, s.name, off)
				}
			}
			if on != want {
				t.Errorf("%s in %s with the lock on:\n got %s\nwant %s", label, s.name, on, want)
			}
		}
	}
}

// capsLoop is a test loop whose keyboards' light the test sets.
func capsLoop(t *testing.T) (*testLoop, *bool, *int) {
	l := newTestLoop(t)
	light, reads := false, 0
	l.app.capsOn = func(time.Time) bool { reads++; return light }
	return l, &light, &reads
}

// U103: the light is read while shown, every capsEvery: each change sets the
// case fix and shows "Keyboard Caps Lock on/off" for 10 s. The first read
// after a show says "on" only; hidden, nothing is read.
func TestCheckCapsLock(t *testing.T) {
	l, light, reads := capsLoop(t)
	app := l.app

	app.checkCapsLock() // first read, light off: no message
	if *reads != 1 || app.kb.KeyboardLock || app.rend.notice != "" {
		t.Fatalf("first read off: reads %d lock %v notice %q", *reads, app.kb.KeyboardLock, app.rend.notice)
	}

	*light = true
	l.advance(int(capsEvery/time.Millisecond) - 1)
	app.checkCapsLock()
	if *reads != 1 || app.kb.KeyboardLock {
		t.Fatalf("read before capsEvery: reads %d lock %v", *reads, app.kb.KeyboardLock)
	}
	l.advance(1)
	app.checkCapsLock()
	if *reads != 2 || !app.kb.KeyboardLock || app.rend.notice != "Keyboard Caps Lock on" {
		t.Fatalf("lock on: reads %d lock %v notice %q", *reads, app.kb.KeyboardLock, app.rend.notice)
	}
	if left := app.rend.noticeEnd.Sub(l.t); left != capsNoticeTime {
		t.Errorf("notice shows for %v, want %v", left, capsNoticeTime)
	}

	app.rend.notice = ""
	l.advance(int(capsEvery / time.Millisecond))
	app.checkCapsLock() // no change: no new message
	if *reads != 3 || app.rend.notice != "" {
		t.Fatalf("no change: reads %d notice %q", *reads, app.rend.notice)
	}

	*light = false
	l.advance(int(capsEvery / time.Millisecond))
	app.checkCapsLock()
	if app.kb.KeyboardLock || app.rend.notice != "Keyboard Caps Lock off" {
		t.Fatalf("lock off: lock %v notice %q", app.kb.KeyboardLock, app.rend.notice)
	}

	// Hiding clears the notice: at the next show it may no longer be true.
	app.togglePending = true
	app.applyToggle()
	if app.rend.notice != "" {
		t.Fatalf("hide kept the notice %q", app.rend.notice)
	}
	// Hidden: no reads. Shown again with the light on: read at once, "on" again.
	*light = true
	l.advance(10 * int(capsEvery/time.Millisecond))
	app.checkCapsLock()
	if *reads != 4 {
		t.Fatalf("hidden: reads %d, want 4", *reads)
	}
	app.togglePending = true
	app.applyToggle()
	app.checkCapsLock()
	if *reads != 5 || !app.kb.KeyboardLock || app.rend.notice != "Keyboard Caps Lock on" {
		t.Fatalf("show with lock on: reads %d lock %v notice %q", *reads, app.kb.KeyboardLock, app.rend.notice)
	}

	// Shown again with the light still on (no change since the last read): "on" again.
	app.togglePending = true
	app.applyToggle()
	app.rend.notice = ""
	app.togglePending = true
	app.applyToggle()
	app.checkCapsLock()
	if app.rend.notice != "Keyboard Caps Lock on" {
		t.Errorf("show again, lock still on: notice %q", app.rend.notice)
	}
}

// U104: a letter pressed through the loop after the light came on goes out
// with Shift; after it went off, without.
func TestCapsLockLetterThroughLoop(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	l, light, _ := capsLoop(t)
	app := l.app
	cursorOn(t, app.kb, "q")
	press := func() []keyEvent {
		app.handleAction(Action{Type: ActionPress}, app.kb, app.inj, app.out())
		return l.keys()
	}
	want := func(name string, evs []keyEvent, shift bool) {
		t.Helper()
		got := slices.ContainsFunc(evs, func(e keyEvent) bool { return e.code == KEY_LEFTSHIFT && e.value == 1 })
		hasQ := slices.ContainsFunc(evs, func(e keyEvent) bool { return e.code == KEY_Q && e.value == 1 })
		if got != shift || !hasQ {
			t.Errorf("%s: Shift %v q %v, want Shift %v: %v", name, got, hasQ, shift, evs)
		}
	}
	*light = true
	app.checkCapsLock()
	want("lock on", press(), true)
	*light = false
	l.advance(int(capsEvery / time.Millisecond))
	app.checkCapsLock()
	want("lock off", press(), false)
}

// U105: a newer flash covers the Caps Lock notice only while the flash lasts;
// the notice then shows for the rest of its 10 s.
func TestNoticeSurvivesFlash(t *testing.T) {
	r := &Renderer{}
	start := time.Now()
	r.Notice("Keyboard Caps Lock on", start.Add(capsNoticeTime))
	r.Flash("Super pressed")
	if _, text := r.statusMessage(start); text != "Super pressed" {
		t.Errorf("during the flash: %q", text)
	}
	if _, text := r.statusMessage(r.flashEnd.Add(time.Millisecond)); text != "Keyboard Caps Lock on" {
		t.Errorf("after the flash: %q, want the notice back", text)
	}
	r.FlashGlyph("⟹", "12")
	if g, text := r.statusMessage(start); g != "⟹" || text != "12" {
		t.Errorf("glyph flash: %q %q", g, text)
	}
	if g, text := r.statusMessage(r.noticeEnd); g != "" || text != "" {
		t.Errorf("after 10 s: %q %q, want nothing", g, text)
	}
}

// U106: the notice ends with a redraw once its time is up, not before.
func TestExpireNotice(t *testing.T) {
	l := newTestLoop(t)
	app := l.app
	app.rend.notice, app.rend.noticeEnd = "Keyboard Caps Lock on", l.t.Add(time.Second)
	app.expireTextFlash()
	if app.rend.notice == "" {
		t.Fatal("notice ended early")
	}
	l.advance(1001)
	app.expireTextFlash()
	if app.rend.notice != "" || app.rend.dirtyFrames == 0 {
		t.Errorf("after its time: notice %q dirty %d", app.rend.notice, app.rend.dirtyFrames)
	}
}

// U107: the reader says "on" when any listed keyboard's light is on and reads
// the list again every capsRescan (keyboards plugged in or out). A failed read
// keeps the last light (list or keyboard); a keyboard that went away reads off.
func TestCapsReader(t *testing.T) {
	dev := func(node, leds string) string {
		return "N: Name=\"kb\"\nH: Handlers=kbd leds " + node + "\nB: LED=" + leds + "\n\n"
	}
	text, lists := dev("event4", "7"), 0
	var listErr error
	lit, errs := map[string]bool{}, map[string]error{}
	c := &capsReader{
		list:  func() ([]byte, error) { lists++; return []byte(text), listErr },
		light: func(node string) (bool, error) { return lit[node], errs[node] },
	}
	t0 := time.Unix(1000, 0)
	if c.on(t0) || lists != 1 {
		t.Fatalf("light off: on, or lists %d", lists)
	}
	lit["event4"] = true
	if !c.on(t0.Add(capsEvery)) || lists != 1 {
		t.Fatalf("light on: off, or lists %d (want the list kept)", lists)
	}

	// A read that fails (no permission, interrupted) keeps the last light.
	errs["event4"] = syscall.EACCES
	lit["event4"] = false
	if !c.on(t0.Add(2 * capsEvery)) {
		t.Fatal("failed read: off, want the last light (on)")
	}
	errs["event4"] = nil

	// A second keyboard is plugged in; its light is on, the first one's off.
	text += dev("event20", "2")
	lit["event4"], lit["event20"] = false, true
	if c.on(t0.Add(capsRescan - time.Millisecond)) {
		t.Fatal("new keyboard seen before the rescan")
	}
	if !c.on(t0.Add(capsRescan)) || lists != 2 {
		t.Fatalf("after the rescan: off, or lists %d", lists)
	}
	lit["event4"], lit["event20"] = true, false // the first one on, a later one off
	if !c.on(t0.Add(capsRescan + capsEvery)) {
		t.Fatal("first keyboard on, second off: off, want on (any light counts)")
	}

	// The first keyboard is unplugged: only the second one counts.
	text = dev("event20", "2")
	lit["event4"], lit["event20"] = true, false
	if c.on(t0.Add(2 * capsRescan)) {
		t.Fatal("unplugged keyboard still read")
	}

	// The list cannot be read: the last list stays.
	listErr = os.ErrPermission
	lit["event20"] = true
	if !c.on(t0.Add(3 * capsRescan)) {
		t.Fatal("list read failed: off, want the last list read")
	}

	// A keyboard gone between two list reads reads off, whatever it showed before.
	errs["event20"] = syscall.ENODEV
	if c.on(t0.Add(3*capsRescan + capsEvery)) {
		t.Fatal("keyboard gone (ENODEV): on, want off")
	}
	errs["event20"], lit["event20"] = nil, true
	if !c.on(t0.Add(3*capsRescan + 2*capsEvery)) {
		t.Fatal("keyboard back: off, want on")
	}
	errs["event20"] = fmt.Errorf("open: %w", syscall.ENOENT) // the node removed: open fails
	if c.on(t0.Add(3*capsRescan + 3*capsEvery)) {
		t.Fatal("keyboard gone (ENOENT): on, want off")
	}
}

// U110: a keyboard whose reads keep failing keeps its last light for
// capsRescan, then reads off, so letters never stay flipped on an old read. A
// good read ends the failing run; the next one starts its own.
func TestCapsReaderFailingReads(t *testing.T) {
	lit, fail := true, error(nil)
	c := &capsReader{
		list:  func() ([]byte, error) { return []byte("H: Handlers=kbd leds event4\nB: LED=7\n"), nil },
		light: func(string) (bool, error) { return lit, fail },
	}
	t0 := time.Unix(1000, 0)
	if !c.on(t0) {
		t.Fatal("light on: off")
	}
	fail = syscall.EIO
	for _, c2 := range []struct {
		at   time.Duration
		want bool
	}{{capsEvery, true}, {capsEvery + capsRescan - time.Millisecond, true}, {capsEvery + capsRescan, false}} {
		if got := c.on(t0.Add(c2.at)); got != c2.want {
			t.Fatalf("failing since %v, at %v: %v, want %v", capsEvery, c2.at, got, c2.want)
		}
	}
	fail = nil
	if !c.on(t0.Add(2 * capsRescan)) {
		t.Fatal("good read again: off, want on")
	}
	fail = syscall.EINTR
	if !c.on(t0.Add(2*capsRescan + capsEvery)) {
		t.Fatal("new failing run: off at once, want the last light for capsRescan")
	}
}

// U111: a failing keyboard and a failing list are each logged once, however
// often they are read; the keyboard line says how to get access.
func TestCapsReaderLogsOnce(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	listErr := error(nil)
	c := &capsReader{
		list:  func() ([]byte, error) { return []byte("H: Handlers=kbd leds event4\nB: LED=7\n"), listErr },
		light: func(string) (bool, error) { return false, syscall.EACCES },
	}
	t0 := time.Unix(1000, 0)
	for i := range 10 {
		if i == 3 {
			listErr = os.ErrPermission
		}
		c.on(t0.Add(time.Duration(i) * capsRescan))
	}
	out := buf.String()
	if n := strings.Count(out, "cannot read the light of /dev/input/event4"); n != 1 {
		t.Errorf("keyboard failure logged %d times, want 1:\n%s", n, out)
	}
	if n := strings.Count(out, "cannot read the keyboard list"); n != 1 {
		t.Errorf("list failure logged %d times, want 1:\n%s", n, out)
	}
	if !strings.Contains(out, "udev rule or the input group") {
		t.Errorf("no access hint in %q", out)
	}
}

// U112: only bit 1 of the LED byte is Caps Lock (bit 0 Num Lock, bit 2 Scroll Lock).
func TestCapsBit(t *testing.T) {
	for b, want := range map[byte]bool{0: false, 1: false, 2: true, 3: true, 4: false, 5: false, 7: true} {
		if got := capsBit(b); got != want {
			t.Errorf("capsBit(%#x) = %v, want %v", b, got, want)
		}
	}
}

// U108: the ioctl is EVIOCGLED with a one-byte buffer and Caps Lock is bit 1;
// ledOn returns the error of a node that is not a keyboard or not there.
func TestLedOn(t *testing.T) {
	const iocRead = 2
	if want := uint32(iocRead<<30 | 1<<16 | 'E'<<8 | 0x19); eviocgled1 != want {
		t.Errorf("eviocgled1 = %#x, want EVIOCGLED(1) %#x", eviocgled1, want)
	}
	if ledCapsL != 1 {
		t.Errorf("ledCapsL = %d, want LED_CAPSL 1", ledCapsL)
	}
	if _, err := os.Stat("/dev/input"); err != nil {
		t.Skip("no /dev/input here: ledOn opens nodes under it")
	}
	if on, err := ledOn("../null"); on || !errors.Is(err, syscall.ENOTTY) {
		t.Errorf("/dev/null: on %v err %v, want off and ENOTTY", on, err)
	}
	if on, err := ledOn("no-such-event"); on || !errors.Is(err, syscall.ENOENT) {
		t.Errorf("missing node: on %v err %v, want off and ENOENT", on, err)
	}
}

// U109: in a pass, the light is read before the pad: a press that comes in the
// first pass after a show already goes out with the lock's case (the running
// app's input loop and the single-goroutine loop alike).
func TestCapsReadBeforePad(t *testing.T) {
	old := keyHoldDuration
	keyHoldDuration = 0
	t.Cleanup(func() { keyHoldDuration = old })
	for _, name := range []string{"inputLoop", "loop"} {
		l, light, _ := capsLoop(t)
		app := l.app
		app.kb.KeyboardLock = false // as left before a hide
		*light = true
		cursorOn(t, app.kb, "q")
		l.pad.events = []Action{{Type: ActionPress}}
		l.pad.onRead = func() { app.running.Store(false) } // one pass
		if name == "inputLoop" {
			app.inputLoop()
		} else {
			app.loop()
		}
		evs := l.keys()
		if !slices.ContainsFunc(evs, func(e keyEvent) bool { return e.code == KEY_LEFTSHIFT && e.value == 1 }) {
			t.Errorf("%s: q in the first pass sent %v, want it with Shift", name, evs)
		}
	}
}

// U113: follow_caps_lock: on by default; false gives no source, so nothing is
// read (letters sent as shown, no message); the file round-trips it and a bad
// value keeps the default. The wiring in Run is C63's (bench).
func TestFollowCapsLockSetting(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Keys.FollowCapsLock || capsSource(cfg) == nil {
		t.Fatalf("default: follow %v, source nil %v; want on", cfg.Keys.FollowCapsLock, capsSource(cfg) == nil)
	}
	cfg = DefaultConfig()
	if err := parseINI(strings.NewReader("[keys]\nfollow_caps_lock = false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Keys.FollowCapsLock || capsSource(cfg) != nil {
		t.Fatalf("false: follow %v, source nil %v; want off", cfg.Keys.FollowCapsLock, capsSource(cfg) == nil)
	}
	var buf strings.Builder
	if err := writeINI(&buf, cfg); err != nil {
		t.Fatal(err)
	}
	back := DefaultConfig()
	if err := parseINI(strings.NewReader(buf.String()), &back); err != nil {
		t.Fatal(err)
	}
	if back.Keys.FollowCapsLock {
		t.Error("round trip lost follow_caps_lock = false")
	}
	cfg = DefaultConfig()
	if err := parseINI(strings.NewReader("[keys]\nfollow_caps_lock = maybe\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Keys.FollowCapsLock {
		t.Error("bad value: follow off, want the default (on)")
	}
}
