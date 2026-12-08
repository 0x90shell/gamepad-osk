package main

import "math"

// keyRadiusFrac is the corner radius of rounded keys, as a fraction of key height.
const keyRadiusFrac = 0.16

// roundRect is a rounded rectangle in pixel pieces: up to three plain rects and
// four Rad x Rad corners (top-left, top-right, bottom-left, bottom-right). Rad 0 means a plain rect.
type roundRect struct {
	Rects   []FRect
	Corners [4]FRect
	Rad     int32
}

// roundRectPieces rounds to whole pixels once, so pieces don't overlap or leave gaps.
// The radius is clamped to half the width and height.
func roundRectPieces(rect FRect, radius float32) roundRect {
	if radius < 1 {
		return roundRect{Rects: []FRect{rect}}
	}
	x0 := float32(math.Round(float64(rect.X)))
	y0 := float32(math.Round(float64(rect.Y)))
	w := float32(math.Round(float64(rect.W)))
	h := float32(math.Round(float64(rect.H)))
	rad := float32(min(math.Round(float64(radius)), math.Floor(float64(w)/2), math.Floor(float64(h)/2)))
	if rad < 1 {
		return roundRect{Rects: []FRect{rect}}
	}

	var p roundRect
	if band := h - 2*rad; band > 0 {
		p.Rects = append(p.Rects, FRect{X: x0, Y: y0 + rad, W: w, H: band})
	}
	if mid := w - 2*rad; mid > 0 {
		p.Rects = append(p.Rects,
			FRect{X: x0 + rad, Y: y0, W: mid, H: rad},
			FRect{X: x0 + rad, Y: y0 + h - rad, W: mid, H: rad})
	}
	p.Corners = [4]FRect{
		{X: x0, Y: y0, W: rad, H: rad},
		{X: x0 + w - rad, Y: y0, W: rad, H: rad},
		{X: x0, Y: y0 + h - rad, W: rad, H: rad},
		{X: x0 + w - rad, Y: y0 + h - rad, W: rad, H: rad},
	}
	p.Rad = int32(rad)
	return p
}

// circleMask is the alpha (0-255) of a circle of radius rad in a 2rad grid, from 4x4 samples per pixel.
func circleMask(rad int32) []uint8 {
	const n = 4 // samples per pixel side
	size := int(2 * rad)
	r := float64(rad)
	mask := make([]uint8, size*size)
	for y := range size {
		for x := range size {
			in := 0
			for sy := range n {
				for sx := range n {
					dx := float64(x) + (float64(sx)+0.5)/n - r
					dy := float64(y) + (float64(sy)+0.5)/n - r
					if dx*dx+dy*dy <= r*r {
						in++
					}
				}
			}
			mask[y*size+x] = uint8(in * 255 / (n * n)) //nolint:gosec // G115: at most 255
		}
	}
	return mask
}

// shapeMask is the coverage of a w x h rounded rect. The straight parts are 255 and the corners come from circleMask.
func shapeMask(w, h int32, radius float32) []uint8 {
	mask := make([]uint8, w*h)
	p := roundRectPieces(FRect{W: float32(w), H: float32(h)}, radius)
	for _, rc := range p.Rects {
		for y := int32(rc.Y); y < int32(rc.Y+rc.H); y++ {
			for x := int32(rc.X); x < int32(rc.X+rc.W); x++ {
				mask[y*w+x] = 255
			}
		}
	}
	if p.Rad == 0 {
		return mask
	}
	circle := circleMask(p.Rad)
	for i, c := range p.Corners {
		ox, oy := int32(i%2)*p.Rad, int32(i/2)*p.Rad // quadrant offset in the circle
		for y := range p.Rad {
			for x := range p.Rad {
				mask[(int32(c.Y)+y)*w+int32(c.X)+x] = circle[(oy+y)*2*p.Rad+ox+x]
			}
		}
	}
	return mask
}

// shapeSpec is a shape's cache key, so every input that changes its look must be a field.
// Sizes are window pixels, not scaled for HiDPI.
type shapeSpec struct {
	W, H      int32
	Radius    float32
	Bg        Color
	Border    Color // drawn as the outer shape, Bg BorderW px inside it
	BorderW   int32 // Bordered shapes use at least 1
	Bordered  bool
	Shadow    Color // drawn ShadowOff px below the shape
	ShadowOff int32 // 0 = no shadow
}

// rasterShape renders straight-alpha RGBA in this order: shadow, border, fill.
func rasterShape(s shapeSpec) []byte {
	ih := s.H + s.ShadowOff
	px := make([]byte, s.W*ih*4)
	layer := func(mask []uint8, x0, y0, mw int32, col Color) {
		for i, m := range mask {
			if m == 0 {
				continue
			}
			x, y := x0+int32(i)%mw, y0+int32(i)/mw //nolint:gosec // G115: mask index fits in int32
			blendOver(px[(y*s.W+x)*4:], col, float64(m)/255*float64(col.A)/255)
		}
	}
	if s.ShadowOff > 0 {
		layer(shapeMask(s.W, s.H, s.Radius), 0, s.ShadowOff, s.W, s.Shadow)
	}
	if s.Bordered {
		bw := max(1, s.BorderW)
		layer(shapeMask(s.W, s.H, s.Radius), 0, 0, s.W, s.Border)
		if s.W > 2*bw && s.H > 2*bw {
			layer(shapeMask(s.W-2*bw, s.H-2*bw, s.Radius-float32(bw)), bw, bw, s.W-2*bw, s.Bg)
		}
	} else {
		layer(shapeMask(s.W, s.H, s.Radius), 0, 0, s.W, s.Bg)
	}
	return px
}

func blendOver(dst []byte, col Color, a float64) {
	da := float64(dst[3]) / 255
	oa := a + da*(1-a)
	if oa == 0 {
		return
	}
	mix := func(sc uint8, dc byte) byte {
		return byte((float64(sc)*a+float64(dc)*da*(1-a))/oa + 0.5)
	}
	dst[0] = mix(col.R, dst[0])
	dst[1] = mix(col.G, dst[1])
	dst[2] = mix(col.B, dst[2])
	dst[3] = byte(oa*255 + 0.5)
}

// maxShapeTex bounds the shape cache. A layout needs about 13.
// On amdgpu, VRAM grows far faster than the pixels (100 MB at 500 textures),
// so the cache is cleared instead of growing.
const maxShapeTex = 64

// drawShape draws from the cache, or with SDL fills if the texture can't be made.
func (r *Renderer) drawShape(x, y float32, s shapeSpec) {
	tex, ok := r.shapeTex[s]
	if !ok {
		if len(r.shapeTex) >= maxShapeTex {
			r.flushShapeCache()
		}
		tex = SDL3CreateTextureRGBA(r.renderer, s.W, s.H+s.ShadowOff, rasterShape(s))
		r.shapeTex[s] = tex // nil too, so a failure isn't retried
	}
	if tex == nil {
		r.drawShapeFallback(x, y, s)
		return
	}
	dst := FRect{X: x, Y: y, W: float32(s.W), H: float32(s.H + s.ShadowOff)}
	SDL3RenderTexture(r.renderer, tex, nil, &dst)
}

// drawShapeFallback draws square SDL fills: shadow, fill, outline.
func (r *Renderer) drawShapeFallback(x, y float32, s shapeSpec) {
	rect := FRect{X: x, Y: y, W: float32(s.W), H: float32(s.H)}
	if s.ShadowOff > 0 {
		setColor(r.renderer, s.Shadow)
		SDL3RenderFillRect(r.renderer, FRect{X: x, Y: y + float32(s.ShadowOff), W: rect.W, H: rect.H})
	}
	setColor(r.renderer, s.Bg)
	SDL3RenderFillRect(r.renderer, rect)
	if s.Bordered {
		setColor(r.renderer, s.Border)
		for i := range max(1, s.BorderW) {
			f := float32(i)
			SDL3RenderRect(r.renderer, FRect{X: x + f, Y: y + f, W: rect.W - 2*f, H: rect.H - 2*f})
		}
	}
}

func (r *Renderer) flushShapeCache() {
	for k, tex := range r.shapeTex {
		SDL3DestroyTexture(tex)
		delete(r.shapeTex, k)
	}
}

// shapeFor builds the cache key. Square keys use radius 0.
func (r *Renderer) shapeFor(rect FRect, radius float32, bg Color, shadow bool) shapeSpec {
	if !r.roundKeys {
		radius = 0
	}
	s := shapeSpec{W: int32(rect.W), H: int32(rect.H), Radius: radius, Bg: bg}
	if shadow {
		s.ShadowOff = shadowOffset(r.unit, r.pad)
		s.Shadow = shadowColor(r.theme)
	}
	return s
}

func (r *Renderer) fillShape(rect FRect, radius float32, col Color) {
	r.drawShape(rect.X, rect.Y, r.shapeFor(rect, radius, col, false))
}

// fillBorderedShape draws a key-like shape with an optional shadow and bg inside a bw px border.
func (r *Renderer) fillBorderedShape(rect FRect, radius float32, bg, border Color, bw int32, shadow bool) {
	s := r.shapeFor(rect, radius, bg, shadow)
	s.Border, s.BorderW, s.Bordered = border, bw, true
	r.drawShape(rect.X, rect.Y, s)
}

func keyRadius(h int32) float32 {
	return keyRadiusFrac * float32(h)
}
