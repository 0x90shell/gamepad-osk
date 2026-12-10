package main

import "math"

// The hold clock: a ring with two hands, on the cursor's key and in the key
// hint. On holds over 1 s a pie fills it, clockwise from 12.

// clockHandsMin is the smallest clock with hands: below it they are a blob
const clockHandsMin = 12

// clockMask is the alpha (0-255) of a size x size clock with steps of
// holdSteps filled, from 4x4 samples per pixel. The hands are cut out of the
// pie, so they still show on it.
func clockMask(size int32, steps int) []uint8 {
	const n = 4 // samples per pixel side
	r := float64(size) / 2
	stroke := max(1.2, float64(size)/9)
	inner := r - stroke
	pie := 2 * math.Pi * float64(steps) / holdSteps
	hands := size >= clockHandsMin
	mask := make([]uint8, size*size)
	for y := range size {
		for x := range size {
			in := 0
			for sy := range n {
				for sx := range n {
					dx := float64(x) + (float64(sx)+0.5)/n - r
					dy := float64(y) + (float64(sy)+0.5)/n - r
					d := math.Hypot(dx, dy)
					if d > r {
						continue
					}
					if d >= inner {
						in++ // the ring
						continue
					}
					angle := math.Atan2(dx, -dy) // 0 at 12, growing clockwise
					if angle < 0 {
						angle += 2 * math.Pi
					}
					filled := angle < pie
					// A hand on the pie's edge is cut out whole, not half: 12 o'clock
					// from the first step, 3 o'clock from the second
					minute := math.Abs(dx) <= stroke/2 && dy <= 0 && -dy <= 0.6*inner
					hour := math.Abs(dy) <= stroke/2 && dx >= 0 && dx <= 0.45*inner
					hand := hands && (minute || hour)
					switch {
					case hand && minute:
						filled = steps > 0
					case hand:
						filled = steps >= 2
					}
					if filled != hand {
						in++
					}
				}
			}
			mask[y*size+x] = uint8(in * 255 / (n * n)) //nolint:gosec // G115: at most 255
		}
	}
	return mask
}

// clockSpec is a clock texture's cache key
type clockSpec struct {
	size  int32
	steps int
	col   Color
}

// maxClockTex bounds the clock cache: two sizes and two colours of 8 steps fit
const maxClockTex = 40

// drawClock draws a clock at x, y, size px wide, with steps eighths filled
func (r *Renderer) drawClock(x, y, size int32, col Color, steps int) {
	s := clockSpec{size, steps, col}
	tex, ok := r.clockTex[s]
	if !ok {
		if len(r.clockTex) >= maxClockTex {
			r.flushClockCache()
		}
		px := make([]byte, size*size*4)
		for i, m := range clockMask(size, steps) {
			if m > 0 {
				blendOver(px[i*4:], col, float64(m)/255*float64(col.A)/255)
			}
		}
		tex = SDL3CreateTextureRGBA(r.renderer, size, size, px)
		r.clockTex[s] = tex // nil too, so a failure isn't retried
	}
	if tex == nil {
		return
	}
	SDL3RenderTexture(r.renderer, tex, nil, &FRect{X: float32(x), Y: float32(y), W: float32(size), H: float32(size)})
}

func (r *Renderer) flushClockCache() {
	for k, tex := range r.clockTex {
		SDL3DestroyTexture(tex)
		delete(r.clockTex, k)
	}
}
