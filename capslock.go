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
	eviocgled1 = 0x80014519 // EVIOCGLED(1)
	ledCapsL   = 1          // LED_CAPSL

	capsEvery      = 250 * time.Millisecond // light read interval while shown
	capsRescan     = 2 * time.Second        // keyboard list rescan interval
	capsNoticeTime = 10 * time.Second       // how long the Caps Lock notice shows
)

// Event nodes in /proc/bus/input/devices text that have a Caps Lock light.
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

// Whether bit n is set in a /proc/bus/input/devices bitmap (highest word first).
func hasBit(bitmap string, n int) bool {
	words := strings.Fields(bitmap)
	i := len(words) - 1 - n/bits.UintSize
	if i < 0 {
		return false
	}
	w, err := strconv.ParseUint(words[i], 16, bits.UintSize)
	return err == nil && w&(1<<(n%bits.UintSize)) != 0
}

// Reads the Caps Lock light of the physical keyboards, never the keys typed.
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

// Nil when follow_caps_lock is off.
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

// Whether any keyboard's light is on. The list is read again every capsRescan.
// A failed read keeps the last light for capsRescan, then reads off.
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
				c.last[node] = false // never leave letters flipped on an old read
			}
		}
		on = on || c.last[node]
	}
	return on
}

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

func capsBit(leds byte) bool {
	return leds&(1<<ledCapsL) != 0
}
