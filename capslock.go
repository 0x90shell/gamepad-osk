package main

import (
	"errors"
	"log"
	"maps"
	"math/bits"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	eviocgled1 = 0x80014519 // EVIOCGLED(1): the first byte of the LED bitmap
	ledCapsL   = 1          // LED_CAPSL

	capsEvery      = 250 * time.Millisecond // how often, while shown, the lights are read
	capsRescan     = 2 * time.Second        // how often the keyboard list is read again
	capsNoticeTime = 10 * time.Second       // how long "Keyboard Caps Lock on/off" shows
)

// capsLockKeyboards lists the event nodes in /proc/bus/input/devices text
// that have a Caps Lock light.
func capsLockKeyboards(data string) []string {
	var out []string
	var handler, leds string
	flush := func() {
		if hasBit(leds, ledCapsL) {
			for part := range strings.FieldsSeq(handler) {
				if strings.HasPrefix(part, "event") {
					out = append(out, part)
				}
			}
		}
		handler, leds = "", ""
	}
	for line := range strings.SplitSeq(data, "\n") {
		switch {
		case strings.HasPrefix(line, "H: Handlers="):
			handler = line[12:]
		case strings.HasPrefix(line, "B: LED="):
			leds = line[7:]
		case line == "":
			flush()
		}
	}
	flush()
	return out
}

// hasBit reports whether a /proc/bus/input/devices bitmap (hex words of the
// kernel's long size, highest word first) sets bit n.
func hasBit(bitmap string, n int) bool {
	words := strings.Fields(bitmap)
	i := len(words) - 1 - n/bits.UintSize
	if i < 0 {
		return false
	}
	w, err := strconv.ParseUint(words[i], 16, bits.UintSize)
	return err == nil && w&(1<<(n%bits.UintSize)) != 0
}

// capsReader reads the Caps Lock light of the physical keyboards. It reads
// only the light (EVIOCGLED), never the keys typed: each node is opened,
// asked and closed again.
type capsReader struct {
	list       func() ([]byte, error)          // the /proc/bus/input/devices text
	light      func(node string) (bool, error) // one keyboard's light (ledOn)
	nodes      []string
	last       map[string]bool      // each keyboard's last light that could be read
	failSince  map[string]time.Time // when each keyboard's reads started failing
	failed     map[string]bool      // keyboards whose failed read was logged
	listFailed bool
	listedAt   time.Time
}

// capsSource is how the loop reads the Caps Lock light: nil (not read, letters
// sent as shown) when follow_caps_lock is off.
func capsSource(cfg Config) func(now time.Time) bool {
	if !cfg.Keys.FollowCapsLock {
		return nil
	}
	return newCapsReader().on
}

func newCapsReader() *capsReader {
	return &capsReader{
		list:  func() ([]byte, error) { return os.ReadFile("/proc/bus/input/devices") },
		light: ledOn,
	}
}

// on reports whether any keyboard's Caps Lock light is on. The keyboard list
// is read again every capsRescan, for keyboards plugged in or out. A read that
// fails keeps that keyboard's last light for capsRescan, then reads off, and
// is logged once; a keyboard that went away reads off.
func (c *capsReader) on(now time.Time) bool {
	if c.last == nil {
		c.last, c.failSince, c.failed = map[string]bool{}, map[string]time.Time{}, map[string]bool{}
	}
	if c.listedAt.IsZero() || now.Sub(c.listedAt) >= capsRescan {
		c.listedAt = now
		data, err := c.list()
		if err == nil {
			c.nodes = capsLockKeyboards(string(data))
			gone := func(n string) bool { return !slices.Contains(c.nodes, n) }
			maps.DeleteFunc(c.last, func(n string, _ bool) bool { return gone(n) })
			maps.DeleteFunc(c.failSince, func(n string, _ time.Time) bool { return gone(n) })
			maps.DeleteFunc(c.failed, func(n string, _ bool) bool { return gone(n) })
		} else if !c.listFailed {
			c.listFailed = true
			log.Printf("Caps Lock: cannot read the keyboard list: %v", err)
		}
	}
	on := false
	for _, node := range c.nodes {
		lit, err := c.light(node)
		switch {
		case err == nil:
			c.last[node] = lit
			delete(c.failSince, node)
		case errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENODEV):
			c.last[node] = false // unplugged
		default:
			if !c.failed[node] {
				c.failed[node] = true
				log.Printf("Caps Lock: cannot read the light of /dev/input/%s: %v"+
					" (the udev rule or the input group gives access)", node, err)
			}
			if _, ok := c.failSince[node]; !ok {
				c.failSince[node] = now
			}
			if now.Sub(c.failSince[node]) >= capsRescan {
				c.last[node] = false // still failing: never leave letters flipped on an old read
			}
		}
		on = on || c.last[node]
	}
	return on
}

// ledOn reads one keyboard's Caps Lock light.
func ledOn(node string) (bool, error) {
	fd, err := syscall.Open("/dev/input/"+node, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return false, err
	}
	defer func() { _ = syscall.Close(fd) }()
	var leds [1]byte
	if err := ioctlPtr(fd, eviocgled1, unsafe.Pointer(&leds[0])); err != nil { //nolint:gosec // G103: ioctl fills a byte
		return false, err
	}
	return capsBit(leds[0]), nil
}

// capsBit reports whether the first byte of an LED bitmap has Caps Lock on.
func capsBit(leds byte) bool {
	return leds&(1<<ledCapsL) != 0
}
