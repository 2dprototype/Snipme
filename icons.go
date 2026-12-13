package main

import (
	"math"
	"embed"
	"image"
	"image/png"

	"github.com/2dprototype/wui"
)

//go:embed assets/ic/*.png
var icFS embed.FS

type mask struct {
	w, h int
	a    []uint8
}

var masks = map[string]*mask{}
var iconCache = map[string]*wui.Image{}

func loadMask(name string) *mask {
	if m, ok := masks[name]; ok {
		return m
	}
	f, err := icFS.Open("assets/ic/" + name + ".png")
	if err != nil {
		masks[name] = nil
		return nil
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil
	}
	b := img.Bounds()
	m := &mask{b.Dx(), b.Dy(), make([]uint8, b.Dx()*b.Dy())}
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			_, _, _, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			m.a[y*m.w+x] = uint8(a >> 8)
		}
	}
	masks[name] = m
	return m
}

// icon returns the named icon tinted with c and resampled (area average) to size x size.
func icon(name string, size int, c wui.Color) *wui.Image {
	key := name + "/" + itoa(size) + "/" + itoa(int(c))
	if im, ok := iconCache[key]; ok {
		return im
	}
	m := loadMask(name)
	if m == nil || size < 4 {
		return nil
	}
	r, g, b := uint32(c)&0xff, (uint32(c)>>8)&0xff, (uint32(c)>>16)&0xff
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		y0, y1 := y*m.h/size, (y+1)*m.h/size
		for x := 0; x < size; x++ {
			x0, x1 := x*m.w/size, (x+1)*m.w/size
			var sum, n uint32
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					sum += uint32(m.a[yy*m.w+xx])
					n++
				}
			}
			a := sum / n
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r*a/255), uint8(g*a/255), uint8(b*a/255), uint8(a)
		}
	}
	im := wui.NewImage(out)
	iconCache[key] = im
	return im
}

func drawIcon(c *wui.Canvas, name string, x, y, size int, col wui.Color) {
	if im := icon(name, size, col); im != nil {
		c.DrawImage(im, wui.Rect(0, 0, size, size), x, y)
	}
}

var rrCache = map[string]*wui.Image{}

// drawRR draws an anti-aliased rounded rectangle (or circle when r >= w/2).
// fill == nil draws only the ring.
func drawRR(c *wui.Canvas, x, y, w, h, r int, fill *wui.Color, ring wui.Color, ringW int) {
	if w < 2 || h < 2 {
		return
	}
	fk := -1
	if fill != nil {
		fk = int(*fill)
	}
	key := itoa(w) + "/" + itoa(h) + "/" + itoa(r) + "/" + itoa(fk) + "/" + itoa(int(ring)) + "/" + itoa(ringW)
	im, ok := rrCache[key]
	if !ok {
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		hw, hh := float64(w)/2, float64(h)/2
		rr := float64(r)
		if rr > hw {
			rr = hw
		}
		if rr > hh {
			rr = hh
		}
		cl := func(v float64) float64 { return math.Max(0, math.Min(1, v)) }
		comp := func(col wui.Color) (float64, float64, float64) {
			return float64(uint32(col) & 0xff), float64((uint32(col) >> 8) & 0xff), float64((uint32(col) >> 16) & 0xff)
		}
		for yy := 0; yy < h; yy++ {
			for xx := 0; xx < w; xx++ {
				px, py := float64(xx)+0.5-hw, float64(yy)+0.5-hh
				qx, qy := math.Abs(px)-(hw-rr), math.Abs(py)-(hh-rr)
				d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - rr
				inside := cl(0.5 - d)
				var R, G, B, A float64
				if fill != nil {
					fr, fg, fb := comp(*fill)
					R, G, B, A = fr*inside, fg*inside, fb*inside, inside
				}
				if ringW > 0 {
					ra := inside * cl(d+float64(ringW)+0.5)
					rr2, rg, rb := comp(ring)
					R, G, B = rr2*ra+R*(1-ra), rg*ra+G*(1-ra), rb*ra+B*(1-ra)
					A = ra + A*(1-ra)
				}
				i := out.PixOffset(xx, yy)
				out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(R), uint8(G), uint8(B), uint8(A*255)
			}
		}
		im = wui.NewImage(out)
		rrCache[key] = im
	}
	c.DrawImage(im, wui.Rect(0, 0, w, h), x, y)
}
