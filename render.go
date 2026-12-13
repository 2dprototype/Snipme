package main

import (
	"fmt"
	"math"

	"github.com/2dprototype/wui"
)

var fontCache = map[string]*wui.Font{}

func fontFor(px int, bold bool) *wui.Font {
	if px < 6 {
		px = 6
	}
	k := fmt.Sprintf("%d/%v", px, bold)
	if f, ok := fontCache[k]; ok {
		return f
	}
	f, _ := wui.NewFont(wui.FontDesc{Name: "Segoe UI", Height: -px, Bold: bold})
	fontCache[k] = f
	return f
}

func col(c [3]uint8) wui.Color { return wui.RGB(c[0], c[1], c[2]) }

// drawAnn paints one annotation. (ox, oy) is where image pixel (0,0) lands and z the zoom.
func drawAnn(c *wui.Canvas, a *Ann, ox, oy int, z float64) {
	X := func(v int) int { return ox + int(math.Round(float64(v)*z)) }
	Y := func(v int) int { return oy + int(math.Round(float64(v)*z)) }
	lw := int(math.Max(1, math.Round(float64(a.W)*z)))
	cl := col(a.Col)
	c.SetStroke(wui.Stroke{Width: lw, Cap: wui.CapRound, Join: wui.JoinRound})
	defer c.SetStroke(wui.Stroke{})
	switch a.Kind {
	case ToolPen:
		if len(a.Pts) == 1 {
			p := a.Pts[0]
			r := lw / 2
			c.FillEllipse(X(p.X)-r, Y(p.Y)-r, lw, lw, cl)
			return
		}
		ps := make([]wui.Point, len(a.Pts))
		for i, p := range a.Pts {
			ps[i] = wui.Point{X: int32(X(p.X)), Y: int32(Y(p.Y))}
		}
		c.Polyline(ps, cl)
	case ToolLine:
		c.Line(X(a.A.X), Y(a.A.Y), X(a.B.X), Y(a.B.Y), cl)
	case ToolArrow:
		x1, y1, x2, y2 := float64(X(a.A.X)), float64(Y(a.A.Y)), float64(X(a.B.X)), float64(Y(a.B.Y))
		ang := math.Atan2(y2-y1, x2-x1)
		hl := math.Max(12, float64(a.W)*4.5*z)
		bx, by := x2-math.Cos(ang)*hl*0.8, y2-math.Sin(ang)*hl*0.8
		c.Line(int(x1), int(y1), int(bx), int(by), cl)
		sp := 0.42
		p := []wui.Point{
			{X: int32(x2), Y: int32(y2)},
			{X: int32(x2 - hl*math.Cos(ang-sp)), Y: int32(y2 - hl*math.Sin(ang-sp))},
			{X: int32(x2 - hl*math.Cos(ang+sp)), Y: int32(y2 - hl*math.Sin(ang+sp))},
		}
		c.SetStroke(wui.Stroke{Width: 1})
		c.FillPolygonOutline(p, cl, cl)
	case ToolRect, ToolEllipse:
		x, y, w, h := normRect(a.A, a.B)
		sx, sy, sw, sh := X(x), Y(y), int(float64(w)*z), int(float64(h)*z)
		if a.Kind == ToolRect {
			if a.Fill {
				c.FillRectOutline(sx, sy, sw, sh, cl, cl)
			} else {
				c.DrawRoundRect(sx, sy, sw, sh, 0, cl)
			}
		} else if a.Fill {
			c.FillEllipseOutline(sx, sy, sw, sh, cl, cl)
		} else {
			c.DrawEllipse(sx, sy, sw, sh, cl)
		}
	case ToolHighlighter:
		x, y, w, h := normRect(a.A, a.B)
		if sw, sh := int(float64(w)*z), int(float64(h)*z); sw < 6000 && sh < 6000 {
			c.FillRectAlpha(X(x), Y(y), sw, sh, cl, 105)
		}
	case ToolRedact:
		x, y, w, h := normRect(a.A, a.B)
		c.FillRect(X(x), Y(y), int(float64(w)*z), int(float64(h)*z), wui.RGB(0, 0, 0))
	case ToolBlur, ToolPixelate:
		if a.Region != nil {
			x, y, w, h := normRect(a.A, a.B)
			if z == 1 {
				c.DrawImage(a.Region, wui.Rect(0, 0, w, h), X(x), Y(y))
			} else {
				c.DrawImageScaled(a.Region, wui.Rect(0, 0, w, h), wui.Rect(X(x), Y(y), int(float64(w)*z), int(float64(h)*z)))
			}
		}
	case ToolText:
		px := int(float64(a.W*3+12) * z)
		c.SetFont(fontFor(px, true))
		c.TextOut(X(a.A.X), Y(a.A.Y), a.Text, cl)
	case ToolStep:
		r := int(float64(a.W*2+10) * z)
		cx, cy := X(a.A.X), Y(a.A.Y)
		c.SetStroke(wui.Stroke{Width: int(math.Max(1, 2*z))})
		c.FillEllipseOutline(cx-r, cy-r, 2*r, 2*r, cl, wui.RGB(255, 255, 255))
		c.SetFont(fontFor(int(float64(r)*1.15), true))
		c.TextRectFormat(cx-r, cy-r, 2*r, 2*r, fmt.Sprint(a.N), wui.FormatCenter, wui.RGB(255, 255, 255))
	}
}

func (d *Doc) drawAll(c *wui.Canvas, ox, oy int, z float64, live *Ann) {
	if d.img == nil {
		return
	}
	w, h := d.base.Bounds().Dx(), d.base.Bounds().Dy()
	if z == 1 {
		c.DrawImage(d.img, wui.Rect(0, 0, w, h), ox, oy)
	} else {
		c.DrawImageScaled(d.img, wui.Rect(0, 0, w, h), wui.Rect(ox, oy, int(float64(w)*z), int(float64(h)*z)))
	}
	for i := range d.anns {
		drawAnn(c, &d.anns[i], ox, oy, z)
	}
	if live != nil {
		drawAnn(c, live, ox, oy, z)
	}
}
