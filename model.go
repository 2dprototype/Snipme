package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/2dprototype/wui"
)

type Tool int

const (
	ToolPen Tool = iota
	ToolHighlighter
	ToolLine
	ToolArrow
	ToolRect
	ToolEllipse
	ToolText
	ToolStep
	ToolBlur
	ToolPixelate
	ToolRedact
	ToolCrop
	ToolEraser
	ToolPicker
	ToolRotate
	ToolFlip
)

var toolNames = []string{"Pen (P)", "Highlighter (H)", "Line (L)", "Arrow (A)", "Rectangle (R)", "Ellipse (E)",
	"Text (T)", "Step number (N)", "Blur (B)", "Pixelate (X)", "Redact (D)", "Crop (C)", "Eraser (Z)",
	"Color picker (I)", "Rotate 90° (Ctrl+R)", "Flip horizontal (Ctrl+H)"}

type pt struct{ X, Y int }

// Ann is one annotation, stored in image coordinates.
type Ann struct {
	Kind   Tool
	Pts    []pt
	A, B   pt
	Col    [3]uint8
	W      int
	Fill   bool
	Text   string
	N      int
	Region *wui.Image // blur / pixelate result
}

type snap struct {
	base *image.RGBA
	img  *wui.Image
	anns []Ann
}

type Settings struct {
	AutoCopy     bool   `json:"autoCopy"`
	AutoSave     bool   `json:"autoSave"`
	SaveDir      string `json:"saveDir"`
	CloseToTray  bool   `json:"trayOnClose"`
	AlwaysOnTop  bool   `json:"alwaysOnTop"`
	Mode         int    `json:"mode"`
	Delay        int    `json:"delay"`
	Border       bool   `json:"border"`
	EditAfterSnap bool  `json:"editAfterSnap"`
}

func settingsPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "Snipme", "settings.json")
}

func loadSettings() Settings {
	home, _ := os.UserHomeDir()
	s := Settings{AutoCopy: true, SaveDir: filepath.Join(home, "Pictures", "Snipme"), EditAfterSnap: true}
	if b, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

func (s Settings) save() {
	os.MkdirAll(filepath.Dir(settingsPath()), 0o755)
	b, _ := json.MarshalIndent(s, "", "  ")
	os.WriteFile(settingsPath(), b, 0o644)
}

func encodeBMP(img *image.RGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	row := (w*3 + 3) &^ 3
	size := 54 + row*h
	var b bytes.Buffer
	le := binary.LittleEndian
	b.WriteString("BM")
	binary.Write(&b, le, uint32(size))
	binary.Write(&b, le, uint32(0))
	binary.Write(&b, le, uint32(54))
	binary.Write(&b, le, uint32(40))
	binary.Write(&b, le, int32(w))
	binary.Write(&b, le, int32(h))
	binary.Write(&b, le, uint16(1))
	binary.Write(&b, le, uint16(24))
	binary.Write(&b, le, [6]uint32{0, uint32(row * h), 2835, 2835, 0, 0})
	line := make([]byte, row)
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			i := img.PixOffset(x, y)
			line[x*3], line[x*3+1], line[x*3+2] = img.Pix[i+2], img.Pix[i+1], img.Pix[i]
		}
		b.Write(line)
	}
	return b.Bytes()
}

func saveImage(path string, img *image.RGBA) error {
	os.MkdirAll(filepath.Dir(path), 0o755)
	var data []byte
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 92}); err != nil {
			return err
		}
		data = b.Bytes()
	case ".bmp":
		data = encodeBMP(img)
	default:
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return err
		}
		data = b.Bytes()
	}
	return os.WriteFile(path, data, 0o644)
}

func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok && r.Rect.Min == (image.Point{}) {
		return r
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a == 0 {
				r, g, bl = 0xffff, 0xffff, 0xffff
			} else if a != 0xffff {
				r, g, bl = r*0xffff/a, g*0xffff/a, bl*0xffff/a
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r>>8), uint8(g>>8), uint8(bl>>8), 255
		}
	}
	return out
}

func cropRGBA(src *image.RGBA, x, y, w, h int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for j := 0; j < h; j++ {
		copy(out.Pix[j*out.Stride:j*out.Stride+w*4], src.Pix[src.PixOffset(x, y+j):src.PixOffset(x, y+j)+w*4])
	}
	return out
}

func rotate90(src *image.RGBA) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			copy(out.Pix[out.PixOffset(h-1-y, x):out.PixOffset(h-1-y, x)+4], src.Pix[src.PixOffset(x, y):src.PixOffset(x, y)+4])
		}
	}
	return out
}

func flipH(src *image.RGBA) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			copy(out.Pix[out.PixOffset(w-1-x, y):out.PixOffset(w-1-x, y)+4], src.Pix[src.PixOffset(x, y):src.PixOffset(x, y)+4])
		}
	}
	return out
}

func flipV(src *image.RGBA) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		copy(out.Pix[y*out.Stride:y*out.Stride+w*4], src.Pix[(h-1-y)*src.Stride:(h-1-y)*src.Stride+w*4])
	}
	return out
}

func pixelate(src *image.RGBA, bs int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(src.Bounds())
	for by := 0; by < h; by += bs {
		for bx := 0; bx < w; bx += bs {
			var r, g, b, n int
			for y := by; y < by+bs && y < h; y++ {
				for x := bx; x < bx+bs && x < w; x++ {
					i := src.PixOffset(x, y)
					r += int(src.Pix[i])
					g += int(src.Pix[i+1])
					b += int(src.Pix[i+2])
					n++
				}
			}
			for y := by; y < by+bs && y < h; y++ {
				for x := bx; x < bx+bs && x < w; x++ {
					i := out.PixOffset(x, y)
					out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
				}
			}
		}
	}
	return out
}

func boxBlur(src *image.RGBA, r int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	cur := src
	for pass := 0; pass < 3; pass++ {
		tmp := image.NewRGBA(src.Bounds())
		for y := 0; y < h; y++ { // horizontal
			var s [3]int
			cnt := 0
			for x := -r; x <= r; x++ {
				xx := clampI(x, 0, w-1)
				i := cur.PixOffset(xx, y)
				s[0] += int(cur.Pix[i]); s[1] += int(cur.Pix[i+1]); s[2] += int(cur.Pix[i+2]); cnt++
			}
			for x := 0; x < w; x++ {
				i := tmp.PixOffset(x, y)
				tmp.Pix[i], tmp.Pix[i+1], tmp.Pix[i+2], tmp.Pix[i+3] = uint8(s[0]/cnt), uint8(s[1]/cnt), uint8(s[2]/cnt), 255
				a := cur.PixOffset(clampI(x-r, 0, w-1), y)
				b := cur.PixOffset(clampI(x+r+1, 0, w-1), y)
				for k := 0; k < 3; k++ {
					s[k] += int(cur.Pix[b+k]) - int(cur.Pix[a+k])
				}
			}
		}
		out := image.NewRGBA(src.Bounds())
		for x := 0; x < w; x++ { // vertical
			var s [3]int
			cnt := 0
			for y := -r; y <= r; y++ {
				i := tmp.PixOffset(x, clampI(y, 0, h-1))
				s[0] += int(tmp.Pix[i]); s[1] += int(tmp.Pix[i+1]); s[2] += int(tmp.Pix[i+2]); cnt++
			}
			for y := 0; y < h; y++ {
				i := out.PixOffset(x, y)
				out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(s[0]/cnt), uint8(s[1]/cnt), uint8(s[2]/cnt), 255
				a := tmp.PixOffset(x, clampI(y-r, 0, h-1))
				b := tmp.PixOffset(x, clampI(y+r+1, 0, h-1))
				for k := 0; k < 3; k++ {
					s[k] += int(tmp.Pix[b+k]) - int(tmp.Pix[a+k])
				}
			}
		}
		cur = out
	}
	return cur
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absI(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func normRect(a, b pt) (x, y, w, h int) {
	x, y = a.X, a.Y
	if b.X < x {
		x = b.X
	}
	if b.Y < y {
		y = b.Y
	}
	return x, y, absI(b.X - a.X), absI(b.Y - a.Y)
}

func distSeg(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l := dx*dx + dy*dy
	t := 0.0
	if l > 0 {
		t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/l))
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// hit tells whether the annotation is under the image point (x, y).
func (a *Ann) hit(x, y int, tol float64) bool {
	fx, fy := float64(x), float64(y)
	switch a.Kind {
	case ToolPen:
		for i := 1; i < len(a.Pts); i++ {
			if distSeg(fx, fy, float64(a.Pts[i-1].X), float64(a.Pts[i-1].Y), float64(a.Pts[i].X), float64(a.Pts[i].Y)) <= tol+float64(a.W)/2 {
				return true
			}
		}
		return len(a.Pts) == 1 && math.Hypot(fx-float64(a.Pts[0].X), fy-float64(a.Pts[0].Y)) <= tol+float64(a.W)
	case ToolLine, ToolArrow:
		return distSeg(fx, fy, float64(a.A.X), float64(a.A.Y), float64(a.B.X), float64(a.B.Y)) <= tol+float64(a.W)/2
	case ToolRect, ToolEllipse:
		rx, ry, rw, rh := normRect(a.A, a.B)
		if a.Fill {
			return x >= rx-int(tol) && x <= rx+rw+int(tol) && y >= ry-int(tol) && y <= ry+rh+int(tol)
		}
		in := x >= rx-int(tol) && x <= rx+rw+int(tol) && y >= ry-int(tol) && y <= ry+rh+int(tol)
		inner := x > rx+int(tol) && x < rx+rw-int(tol) && y > ry+int(tol) && y < ry+rh-int(tol)
		return in && !inner
	case ToolHighlighter, ToolBlur, ToolPixelate, ToolRedact:
		rx, ry, rw, rh := normRect(a.A, a.B)
		return x >= rx && x <= rx+rw && y >= ry && y <= ry+rh
	case ToolText:
		sz := a.W*3 + 12
		return x >= a.A.X && x <= a.A.X+len(a.Text)*sz*6/10+4 && y >= a.A.Y && y <= a.A.Y+sz+4
	case ToolStep:
		r := a.W*2 + 10
		return math.Hypot(fx-float64(a.A.X), fy-float64(a.A.Y)) <= float64(r)
	}
	return false
}
