package main

import (
	"math"
	"testing"
)

var allOutlines = []padOutline{outlineGeneric, outlinePlayStation, outlineXbox, outlineNintendo, outline8BitDo}

// outlineMargin is the clear space between a control's border and the body's line
const outlineMargin = 4.0

// Every control but the bars, with its border, lies inside its body and at
// least outlineMargin from the line; the bars lie above the body
func TestOutlineControlsInside(t *testing.T) {
	for _, o := range allOutlines {
		body := parsePath(outlineSpecs[o].body, 32)
		for _, c := range padControls(o) {
			if c.shape == shapeBar {
				for _, p := range controlPoints(c) {
					if insidePath(p, body) || pathDist(p, body) < outlineStroke/2+outlineMargin {
						t.Errorf("outline %d: %s point %v is not clear above the body", o, c.place, p)
						break
					}
				}
				continue
			}
			for _, p := range controlPoints(c) {
				if !insidePath(p, body) {
					t.Errorf("outline %d: %s point %v is outside the body", o, c.place, p)
					break
				}
				if d := pathDist(p, body); d < outlineStroke/2+outlineMargin {
					t.Errorf("outline %d: %s point %v is %.1f from the line", o, c.place, p, d)
					break
				}
			}
		}
	}
}

// controlPoints samples a control's edge with its 1 px border at 1x: the
// box's edge for a rect, the circle's for a circle
func controlPoints(c padControl) []fpoint {
	const border = 1.25
	var out []fpoint
	if c.shape == shapeCircle {
		ctr, r := c.center(), c.W/2+border
		for k := range 64 {
			a := 2 * math.Pi * float64(k) / 64
			out = append(out, fpoint{ctr.X + r*math.Cos(a), ctr.Y + r*math.Sin(a)})
		}
		return out
	}
	x, y, w, h := c.X-border, c.Y-border, c.W+2*border, c.H+2*border
	for k := range 9 {
		f := float64(k) / 8
		out = append(out, fpoint{x + w*f, y}, fpoint{x + w*f, y + h}, fpoint{x, y + h*f}, fpoint{x + w, y + h*f})
	}
	return out
}

// No two controls overlap, so a lit one is never hidden
func TestOutlineControlsApart(t *testing.T) {
	for _, o := range allOutlines {
		cs := padControls(o)
		for i := range cs {
			for j := i + 1; j < len(cs); j++ {
				a, b := cs[i], cs[j]
				if a.shape == shapeCircle && b.shape == shapeCircle {
					if math.Hypot(a.center().X-b.center().X, a.center().Y-b.center().Y) < (a.W+b.W)/2 {
						t.Errorf("outline %d: %s and %s overlap", o, a.place, b.place)
					}
					continue
				}
				if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
					t.Errorf("outline %d: %s and %s overlap", o, a.place, b.place)
				}
			}
		}
	}
}

// Every place the page lights has a control on every outline, but guide on 8BitDo
func TestOutlineHasEveryPlace(t *testing.T) {
	for _, o := range allOutlines {
		have := map[string]bool{}
		for _, c := range padControls(o) {
			if have[c.place] {
				t.Errorf("outline %d: %s twice", o, c.place)
			}
			have[c.place] = true
		}
		for _, p := range livePlaces {
			if !have[p] && (p != "guide" || o != outline8BitDo) {
				t.Errorf("outline %d: no %s", o, p)
			}
		}
		if o == outline8BitDo && have["guide"] {
			t.Errorf("8BitDo has a guide")
		}
	}
}

func TestOutlineFor(t *testing.T) {
	want := map[string]padOutline{
		ProfilePlayStation: outlinePlayStation, ProfilePS4: outlinePlayStation, ProfilePS3: outlinePlayStation,
		ProfileXbox: outlineXbox, ProfileXbox360: outlineXbox,
		ProfileNintendo: outlineNintendo, Profile8BitDo: outline8BitDo,
		ProfileGeneric: outlineGeneric, ProfileAuto: outlineGeneric, "": outlineGeneric, "steam": outlineGeneric,
	}
	for id, o := range want {
		if got := outlineFor(id); got != o {
			t.Errorf("outlineFor(%q) = %d, want %d", id, got, o)
		}
	}
	for id := range ControllerProfiles {
		if _, ok := want[id]; !ok {
			t.Errorf("profile %q has no expected outline here", id)
		}
	}
}

func TestParsePath(t *testing.T) {
	sq := parsePath("M0 0 L10 0 L10 10 L0 10 Z", 4)
	if len(sq) != 1 || len(sq[0]) != 5 || sq[0][4] != (fpoint{0, 0}) {
		t.Fatalf("square: %v", sq)
	}
	if !insidePath(fpoint{5, 5}, sq) || insidePath(fpoint{15, 5}, sq) {
		t.Errorf("inside test wrong on a square")
	}
	if d := pathDist(fpoint{5, 5}, sq); d != 5 {
		t.Errorf("distance to the square's line %v, want 5", d)
	}
	// Q from (0,0) by (10,10) to (20,0): the curve's mid point is (10,5)
	q := parsePath("M0 0 Q10 10 20 0", 2)
	if len(q) != 1 || len(q[0]) != 3 || q[0][1] != (fpoint{10, 5}) || q[0][2] != (fpoint{20, 0}) {
		t.Errorf("curve: %v", q)
	}
	// the first point after a command letter joined to its number
	if p := parsePath("M1 2 L3 4", 1); len(p) != 1 || p[0][0] != (fpoint{1, 2}) || p[0][1] != (fpoint{3, 4}) {
		t.Errorf("plain path: %v", p)
	}
	for _, o := range allOutlines {
		if b := parsePath(outlineSpecs[o].body, 8); len(b) != 1 || b[0][0] != b[0][len(b[0])-1] {
			t.Errorf("outline %d: body is not one closed line", o)
		}
	}
}

func TestStrokeRGBA(t *testing.T) {
	col := Color{200, 100, 50, 255}
	// a line along y = 10.25 from x 0 to 40 at scale 2: y 20.5, 8 px wide
	px := strokeRGBA([][]fpoint{{{0, 10.25}, {40, 10.25}}}, 2, 8, 100, 40, col)
	if len(px) != 100*40*4 {
		t.Fatalf("size %d", len(px))
	}
	at := func(x, y int) []byte { o := (y*100 + x) * 4; return px[o : o+4] }
	if a := at(40, 20); a[3] != 255 || a[0] != 200 || a[1] != 100 || a[2] != 50 {
		t.Errorf("on the line: %v", a)
	}
	if a := at(40, 30); a[3] != 0 {
		t.Errorf("off the line: %v", a)
	}
	if a := at(95, 20); a[3] != 0 {
		t.Errorf("past the end: %v", a)
	}
	// the edge is soft: a pixel center 4 px from the middle (half width) is half covered
	if a := at(40, 16); a[3] != 128 {
		t.Errorf("edge pixel alpha %d, want 128", a[3])
	}
}

// The body with its line lies inside the design space, so its picture is not cut
func TestOutlineFitsPicture(t *testing.T) {
	const hw = outlineStroke / 2
	for _, o := range allOutlines {
		for _, l := range parsePath(outlineSpecs[o].body, 64) {
			for _, p := range l {
				if p.X < hw || p.Y < hw || p.X > outlineW-hw || p.Y > outlineH-hw {
					t.Errorf("outline %d: point %v is cut", o, p)
					break
				}
			}
		}
	}
}
