package main

// Pad outlines for the Pad Test page: our own plain line art, five bodies as
// short paths in a 300 x 190 design space, and where each control sits.
// The body is drawn into a texture at the size shown, so it stays sharp.

import (
	"math"
	"strconv"
	"strings"
)

type padOutline int

const (
	outlineGeneric padOutline = iota
	outlinePlayStation
	outlineXbox
	outlineNintendo
	outline8BitDo
)

// The design space every outline is drawn in
const (
	outlineW      = 300
	outlineH      = 190
	outlineStroke = 2.5 // the body's line width
)

type fpoint struct{ X, Y float64 }

type outlineSpec struct {
	body               string // M, L, Q and Z with absolute points
	ls, dpad, rs       fpoint // centres
	face               fpoint // the centre of the four face buttons
	guide              fpoint
	hasGuide           bool
	faceR, stickR      float64
	dpadCell, dpadStep float64 // a d-pad cell's size, and its distance from the centre
}

var outlineSpecs = map[padOutline]outlineSpec{
	outlinePlayStation: {
		body: "M60 40 Q150 25 240 40 Q290 50 295 120 Q300 185 255 185 Q225 185 205 145 L95 145 Q75 185 45 185 Q0 185 5 120 Q10 50 60 40 Z",
		ls:   fpoint{105, 116}, dpad: fpoint{65, 82}, rs: fpoint{195, 116}, face: fpoint{235, 82},
		guide: fpoint{150, 112}, hasGuide: true,
	},
	outlineXbox: {
		body: "M55 45 Q150 20 245 45 Q295 60 298 130 Q300 188 250 180 Q222 175 200 140 L100 140 Q78 175 50 180 Q0 188 2 130 Q5 60 55 45 Z",
		ls:   fpoint{68, 82}, dpad: fpoint{108, 112}, rs: fpoint{192, 112}, face: fpoint{235, 82},
		guide: fpoint{150, 64}, hasGuide: true,
	},
	outlineNintendo: {
		body: "M50 50 Q150 30 250 50 Q292 62 295 125 Q298 182 255 178 Q228 175 210 142 L90 142 Q72 175 45 178 Q2 182 5 125 Q8 62 50 50 Z",
		ls:   fpoint{68, 82}, dpad: fpoint{108, 112}, rs: fpoint{192, 112}, face: fpoint{235, 82},
		guide: fpoint{150, 64}, hasGuide: true,
	},
	outline8BitDo: {
		body: "M45 55 L255 55 Q295 55 295 115 Q295 175 250 175 L50 175 Q5 175 5 115 Q5 55 45 55 Z",
		ls:   fpoint{105, 135}, dpad: fpoint{65, 100}, rs: fpoint{195, 135}, face: fpoint{235, 100},
	},
	outlineGeneric: {
		body: "M50 48 Q150 32 250 48 Q294 58 296 125 Q298 184 252 180 Q226 177 206 143 L94 143 Q74 177 48 180 Q2 184 4 125 Q6 58 50 48 Z",
		ls:   fpoint{105, 114}, dpad: fpoint{65, 82}, rs: fpoint{195, 114}, face: fpoint{235, 82},
		guide: fpoint{150, 64}, hasGuide: true,
	},
}

func init() {
	for k, s := range outlineSpecs {
		s.faceR, s.stickR, s.dpadCell, s.dpadStep = 9, 19, 14, 14
		outlineSpecs[k] = s
	}
}

var outlineNames = map[padOutline]string{outlineGeneric: "generic", outlinePlayStation: "playstation",
	outlineXbox: "xbox", outlineNintendo: "nintendo", outline8BitDo: "8bitdo"}

// outlineFor picks the outline for a profile; any other is generic
func outlineFor(profileID string) padOutline {
	switch profileID {
	case ProfilePlayStation, ProfilePS4, ProfilePS3:
		return outlinePlayStation
	case ProfileXbox, ProfileXbox360:
		return outlineXbox
	case ProfileNintendo:
		return outlineNintendo
	case Profile8BitDo:
		return outline8BitDo
	}
	return outlineGeneric
}

type padShape int

const (
	shapeCircle padShape = iota
	shapeRect
	shapeBar // shoulders and triggers, above the body
)

// padControl is one control's place in the design space
type padControl struct {
	place string // the config name of its place; d-pad: dpad_up etc.
	shape padShape
	X, Y  float64 // the box's top left
	W, H  float64
}

func (c padControl) centre() fpoint { return fpoint{c.X + c.W/2, c.Y + c.H/2} }

// Shoulders and triggers: bars at fixed places above the body
const (
	shoulderLX, shoulderRX = 70, 230
	triggerY, triggerW     = 2, 52
	triggerH               = 12
	shoulderY, shoulderW   = 18, 60
	shoulderH              = 10
)

// padControls lists every control of an outline. The sticks' boxes are
// their bases; l3 and r3 light the stick.
func padControls(o padOutline) []padControl {
	s := outlineSpecs[o]
	circle := func(place string, c fpoint, r float64) padControl {
		return padControl{place, shapeCircle, c.X - r, c.Y - r, 2 * r, 2 * r}
	}
	out := []padControl{
		{"lt", shapeBar, shoulderLX - triggerW/2, triggerY, triggerW, triggerH},
		{"rt", shapeBar, shoulderRX - triggerW/2, triggerY, triggerW, triggerH},
		{"lb", shapeBar, shoulderLX - shoulderW/2, shoulderY, shoulderW, shoulderH},
		{"rb", shapeBar, shoulderRX - shoulderW/2, shoulderY, shoulderW, shoulderH},
		circle("l3", s.ls, s.stickR),
		circle("r3", s.rs, s.stickR),
	}
	half := s.dpadCell / 2
	for _, d := range []struct {
		place  string
		dx, dy float64
	}{{"dpad_up", 0, -1}, {"dpad_down", 0, 1}, {"dpad_left", -1, 0}, {"dpad_right", 1, 0}} {
		c := fpoint{s.dpad.X + d.dx*s.dpadStep, s.dpad.Y + d.dy*s.dpadStep}
		out = append(out, padControl{d.place, shapeRect, c.X - half, c.Y - half, s.dpadCell, s.dpadCell})
	}
	gap := s.faceR + 6
	for _, f := range []struct {
		place  string
		dx, dy float64
	}{{"a", 0, 1}, {"b", 1, 0}, {"x", -1, 0}, {"y", 0, -1}} {
		out = append(out, circle(f.place, fpoint{s.face.X + f.dx*gap, s.face.Y + f.dy*gap}, s.faceR))
	}
	out = append(out,
		padControl{"select", shapeRect, 120, 78, 16, 9},
		padControl{"start", shapeRect, 164, 78, 16, 9})
	if s.hasGuide {
		out = append(out, circle("guide", s.guide, 8))
	}
	return out
}

// parsePath reads a path of M, L, Q and Z with absolute points into closed
// polylines, each Q cut into n straight pieces
func parsePath(d string, n int) [][]fpoint {
	f := strings.Fields(d)
	var out [][]fpoint
	var cur []fpoint
	num := func(i int) float64 {
		v, _ := strconv.ParseFloat(f[i], 64)
		return v
	}
	cmd := ""
	for i := 0; i < len(f); {
		if c := f[i][0]; c >= 'A' && c <= 'Z' {
			cmd = f[i][:1]
			f[i] = f[i][1:]
			if f[i] == "" {
				i++
			}
			if cmd == "Z" {
				if len(cur) > 0 {
					out = append(out, append(cur, cur[0]))
				}
				cur = nil
				continue
			}
		}
		switch cmd {
		case "M":
			if len(cur) > 0 {
				out = append(out, cur)
			}
			cur = []fpoint{{num(i), num(i + 1)}}
			i += 2
		case "L":
			cur = append(cur, fpoint{num(i), num(i + 1)})
			i += 2
		case "Q":
			p0, c, p1 := cur[len(cur)-1], fpoint{num(i), num(i + 1)}, fpoint{num(i + 2), num(i + 3)}
			for k := 1; k <= n; k++ {
				t := float64(k) / float64(n)
				u := 1 - t
				cur = append(cur, fpoint{u*u*p0.X + 2*u*t*c.X + t*t*p1.X, u*u*p0.Y + 2*u*t*c.Y + t*t*p1.Y})
			}
			i += 4
		default:
			i++ // not a command this reader knows
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// segDist is the distance from p to the segment a-b
func segDist(p, a, b fpoint) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = math.Max(0, math.Min(1, ((p.X-a.X)*dx+(p.Y-a.Y)*dy)/l2))
	}
	return math.Hypot(p.X-(a.X+t*dx), p.Y-(a.Y+t*dy))
}

// pathDist is the distance from p to the nearest line of the polylines
func pathDist(p fpoint, lines [][]fpoint) float64 {
	d := math.Inf(1)
	for _, l := range lines {
		for i := 1; i < len(l); i++ {
			d = math.Min(d, segDist(p, l[i-1], l[i]))
		}
	}
	return d
}

// insidePath is the even-odd rule over closed polylines
func insidePath(p fpoint, lines [][]fpoint) bool {
	in := false
	for _, l := range lines {
		for i := 1; i < len(l); i++ {
			a, b := l[i-1], l[i]
			if (a.Y > p.Y) != (b.Y > p.Y) && p.X < a.X+(p.Y-a.Y)*(b.X-a.X)/(b.Y-a.Y) {
				in = !in
			}
		}
	}
	return in
}

// strokeRGBA draws the polylines, scaled by s, as a line lw px wide in col
// on a clear w x h picture: straight-alpha RGBA, as rasterShape. Only the
// pixels near each segment are visited.
func strokeRGBA(lines [][]fpoint, s, lw float64, w, h int32, col Color) []byte {
	px := make([]byte, int(w)*int(h)*4)
	hw := lw / 2
	reach := hw + 1
	for _, l := range lines {
		for i := 1; i < len(l); i++ {
			a := fpoint{l[i-1].X * s, l[i-1].Y * s}
			b := fpoint{l[i].X * s, l[i].Y * s}
			x0 := max(0, int(math.Floor(math.Min(a.X, b.X)-reach)))
			x1 := min(int(w)-1, int(math.Ceil(math.Max(a.X, b.X)+reach)))
			y0 := max(0, int(math.Floor(math.Min(a.Y, b.Y)-reach)))
			y1 := min(int(h)-1, int(math.Ceil(math.Max(a.Y, b.Y)+reach)))
			for y := y0; y <= y1; y++ {
				for x := x0; x <= x1; x++ {
					cov := hw + 0.5 - segDist(fpoint{float64(x) + 0.5, float64(y) + 0.5}, a, b)
					if cov <= 0 {
						continue
					}
					alpha := byte(math.Round(math.Min(1, cov) * float64(col.A)))
					o := (y*int(w) + x) * 4
					if alpha > px[o+3] {
						px[o], px[o+1], px[o+2], px[o+3] = col.R, col.G, col.B, alpha
					}
				}
			}
		}
	}
	return px
}

// outlineSteps is how many pieces a curve is cut into at scale s: about one
// every 3 px
func outlineSteps(s float64) int { return max(8, int(math.Ceil(s*16))) }
