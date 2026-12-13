package main

import (
	"image"
	"syscall"
	"unsafe"

	"github.com/2dprototype/wui"
)

var (
	user32            = syscall.NewLazyDLL("user32.dll")
	dwmapi            = syscall.NewLazyDLL("dwmapi.dll")
	pEnumWindows      = user32.NewProc("EnumWindows")
	pIsVisible        = user32.NewProc("IsWindowVisible")
	pIsIconic         = user32.NewProc("IsIconic")
	pGetTextLen       = user32.NewProc("GetWindowTextLengthW")
	pGetWindowRect    = user32.NewProc("GetWindowRect")
	pSetForeground    = user32.NewProc("SetForegroundWindow")
	pReleaseCapture   = user32.NewProc("ReleaseCapture")
	pSendMessage      = user32.NewProc("SendMessageW")
	pGetMetrics       = user32.NewProc("GetSystemMetrics")
	pDwmGetAttr       = dwmapi.NewProc("DwmGetWindowAttribute")
	enumCb            = syscall.NewCallback(enumProc)
	enumOut           []image.Rectangle
	overlayHwnd       uintptr
)

func metric(i int) int { r, _, _ := pGetMetrics.Call(uintptr(i)); return int(int32(r)) }

func enumProc(hwnd, _ uintptr) uintptr {
	if hwnd == overlayHwnd {
		return 1
	}
	if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
		return 1
	}
	if v, _, _ := pIsIconic.Call(hwnd); v != 0 {
		return 1
	}
	if n, _, _ := pGetTextLen.Call(hwnd); n == 0 {
		return 1
	}
	var cloaked int32
	pDwmGetAttr.Call(hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	if cloaked != 0 {
		return 1
	}
	var r struct{ L, T, R, B int32 }
	if hr, _, _ := pDwmGetAttr.Call(hwnd, 9, uintptr(unsafe.Pointer(&r)), 16); hr != 0 {
		pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	}
	if r.R-r.L < 8 || r.B-r.T < 8 {
		return 1
	}
	enumOut = append(enumOut, image.Rect(int(r.L), int(r.T), int(r.R), int(r.B)))
	return 1
}

func listWindows() []image.Rectangle {
	enumOut = nil
	pEnumWindows.Call(enumCb, 0)
	return enumOut
}

func dim(src *image.RGBA) *image.RGBA {
	out := image.NewRGBA(src.Bounds())
	for i := 0; i < len(src.Pix); i += 4 {
		out.Pix[i] = uint8(int(src.Pix[i]) * 40 / 100)
		out.Pix[i+1] = uint8(int(src.Pix[i+1]) * 40 / 100)
		out.Pix[i+2] = uint8(int(src.Pix[i+2]) * 45 / 100)
		out.Pix[i+3] = 255
	}
	return out
}

var modeNames = []string{"Rectangle", "Freeform", "Window", "Full screen"}

// runOverlay lets the user pick the area. It returns nil when cancelled.
// *mode is updated when the user picks another mode in the bar.
func runOverlay(shot *image.RGBA, vx, vy int, mode *int) *image.RGBA {
	W, H := shot.Bounds().Dx(), shot.Bounds().Dy()
	wins := listWindows()
	for i := range wins {
		wins[i] = wins[i].Sub(image.Pt(vx, vy)).Intersect(image.Rect(0, 0, W, H))
	}
	dimImg := wui.NewImage(dim(shot))
	orig := wui.NewImage(shot)

	var result *image.RGBA
	ow := wui.NewWindow()
	ow.SetClassName("SnipmeOverlay")
	ow.SetHeadless(true)
	ow.SetTopMost(true)
	ow.SetShowInTaskbar(false)
	ow.SetResizable(false)
	ow.SetBounds(vx, vy, W, H)
	ow.SetCursor(wui.CursorCross)

	pb := wui.NewPaintBox()
	pb.SetBounds(0, 0, W, H)
	pb.SetCursor(wui.CursorCross)
	ow.Add(pb)

	var drag bool
	var start, cur image.Point
	var path []image.Point
	var hover image.Rectangle
	scale := 1.0
	type btn struct {
		r  image.Rectangle
		id int
	}
	var btns []btn

	pw, ph := metric(0), metric(1)
	pcx, pcy := -vx+pw/2, -vy

	selRect := func() image.Rectangle {
		return image.Rectangle{Min: start, Max: cur}.Canon().Intersect(image.Rect(0, 0, W, H))
	}
	finish := func(r image.Rectangle) {
		if r.Dx() < 2 || r.Dy() < 2 {
			return
		}
		result = cropRGBA(shot, r.Min.X, r.Min.Y, r.Dx(), r.Dy())
		ow.Close()
	}

	pb.SetOnPaint(func(c *wui.Canvas) {
		c.DrawImage(dimImg, wui.Rect(0, 0, W, H), 0, 0)
		var sel image.Rectangle
		switch *mode {
		case 0:
			if drag {
				sel = selRect()
			}
		case 2:
			sel = hover
		case 1:
			if drag && len(path) > 1 {
				bb := image.Rectangle{Min: path[0], Max: path[0]}
				for _, p := range path {
					bb = bb.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				}
				c.PushDrawRegion(bb.Min.X, bb.Min.Y, bb.Dx(), bb.Dy())
				c.DrawImage(orig, wui.Rect(0, 0, W, H), 0, 0)
				c.PopDrawRegion()
				ps := make([]wui.Point, len(path))
				for i, p := range path {
					ps[i] = wui.Point{X: int32(p.X), Y: int32(p.Y)}
				}
				c.SetStroke(wui.Stroke{Width: 2, Cap: wui.CapRound, Join: wui.JoinRound})
				c.Polyline(ps, wui.RGB(129, 140, 248))
				c.SetStroke(wui.Stroke{})
			}
		}
		if !sel.Empty() {
			c.DrawImage(orig, wui.Rect(sel.Min.X, sel.Min.Y, sel.Dx(), sel.Dy()), sel.Min.X, sel.Min.Y)
			c.SetStroke(wui.Stroke{Width: 2})
			c.DrawRoundRect(sel.Min.X, sel.Min.Y, sel.Dx(), sel.Dy(), 0, wui.RGB(129, 140, 248))
			c.SetStroke(wui.Stroke{})
			if *mode == 0 && drag {
				lbl := " " + itoa(sel.Dx()) + " × " + itoa(sel.Dy()) + " "
				c.SetFont(fontFor(13, true))
				tw, th := c.TextExtent(lbl)
				ly := sel.Min.Y - th - 6
				if ly < 0 {
					ly = sel.Max.Y + 6
				}
				c.FillRoundRect(sel.Min.X, ly, tw+6, th+2, 6, wui.RGB(30, 32, 44))
				c.TextOut(sel.Min.X+3, ly+1, lbl, wui.RGB(235, 237, 245))
			}
		}
		// mode bar
		btns = btns[:0]
		c.SetFont(fontFor(14, false))
		labels := append(append([]string{}, modeNames...), "✕")
		total := 0
		ws := make([]int, len(labels))
		for i, l := range labels {
			tw, _ := c.TextExtent(l)
			ws[i] = tw + 28
			total += ws[i] + 4
		}
		bx, by, bh := pcx-total/2, pcy+16, 38
		c.FillRoundRect(bx-8, by-6, total+12, bh+12, 16, wui.RGB(28, 29, 38))
		c.DrawRoundRect(bx-8, by-6, total+12, bh+12, 16, wui.RGB(70, 72, 92))
		x := bx
		for i, l := range labels {
			bg := wui.RGB(28, 29, 38)
			fg := wui.RGB(200, 204, 220)
			if i == *mode {
				bg = wui.RGB(99, 102, 241)
				fg = wui.RGB(255, 255, 255)
			}
			c.FillRoundRect(x, by, ws[i], bh, 10, bg)
			c.TextRectFormat(x, by, ws[i], bh, l, wui.FormatCenter, fg)
			btns = append(btns, btn{image.Rect(x, by, x+ws[i], by+bh), i})
			x += ws[i] + 4
		}
		hint := "Drag to capture · Esc to cancel"
		switch *mode {
		case 1:
			hint = "Draw around what you want to capture · Esc to cancel"
		case 2:
			hint = "Click a window to capture it · Esc to cancel"
		}
		c.SetFont(fontFor(13, false))
		hw, _ := c.TextExtent(hint)
		c.TextOut(pcx-hw/2, by+bh+14, hint, wui.RGB(235, 237, 245))
		_ = ph
		_ = scale
	})

	pb.SetOnMouseMove(func(x, y int) {
		cur = image.Pt(x, y)
		if drag && *mode == 1 {
			path = append(path, cur)
		}
		if *mode == 2 {
			hover = image.Rectangle{}
			for _, r := range wins {
				if cur.In(r) {
					hover = r
					break
				}
			}
		}
		pb.Paint()
	})
	pb.SetOnMouseDown(func(x, y int, b wui.MouseButton) {
		if b == wui.MouseButtonRight {
			ow.Close()
			return
		}
		p := image.Pt(x, y)
		for _, bt := range btns {
			if p.In(bt.r) {
				if bt.id == 4 {
					ow.Close()
				} else if bt.id == 3 {
					*mode = 3
					result = shot
					ow.Close()
				} else {
					*mode = bt.id
					hover = image.Rectangle{}
					pb.Paint()
				}
				return
			}
		}
		drag, start, cur = true, p, p
		path = []image.Point{p}
		pb.Paint()
	})
	pb.SetOnMouseUp(func(x, y int, b wui.MouseButton) {
		if !drag {
			return
		}
		drag = false
		cur = image.Pt(x, y)
		switch *mode {
		case 0:
			finish(selRect())
		case 2:
			finish(hover)
		case 1:
			if len(path) < 3 {
				pb.Paint()
				return
			}
			bb := image.Rectangle{Min: path[0], Max: path[0]}
			for _, p := range path {
				bb = bb.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
			}
			bb = bb.Intersect(image.Rect(0, 0, W, H))
			if bb.Dx() < 2 || bb.Dy() < 2 {
				return
			}
			out := cropRGBA(shot, bb.Min.X, bb.Min.Y, bb.Dx(), bb.Dy())
			poly := make([]image.Point, len(path))
			for i, p := range path {
				poly[i] = p.Sub(bb.Min)
			}
			for yy := 0; yy < out.Rect.Dy(); yy++ {
				for xx := 0; xx < out.Rect.Dx(); xx++ {
					if !inPoly(poly, xx, yy) {
						i := out.PixOffset(xx, yy)
						out.Pix[i], out.Pix[i+1], out.Pix[i+2] = 255, 255, 255
					}
				}
			}
			result = out
			ow.Close()
		}
	})
	ow.SetShortcut(ow.Close, wui.KeyEscape)
	ow.SetOnShow(func() {
		overlayHwnd = ow.Handle()
		pSetForeground.Call(overlayHwnd)
		pb.Focus()
	})
	ow.ShowOverlay()
	overlayHwnd = 0
	return result
}

func inPoly(p []image.Point, x, y int) bool {
	in := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		if (p[i].Y > y) != (p[j].Y > y) && x < (p[j].X-p[i].X)*(y-p[i].Y)/(p[j].Y-p[i].Y)+p[i].X {
			in = !in
		}
	}
	return in
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
