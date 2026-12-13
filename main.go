package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/2dprototype/wui"
)

//go:embed assets/icon.png
var iconPNG []byte

var palette = [][3]uint8{
	{239, 68, 68}, {249, 115, 22}, {250, 204, 21}, {34, 197, 94}, {20, 184, 166}, {59, 130, 246},
	{99, 102, 241}, {168, 85, 247}, {236, 72, 153}, {255, 255, 255}, {120, 120, 130}, {0, 0, 0},
}

var delays = []int{0, 3, 5, 10}

var (
	cBg      = wui.RGB(20, 21, 28)
	cPanel   = wui.RGB(30, 31, 41)
	cPanel2  = wui.RGB(41, 43, 57)
	cHover   = wui.RGB(52, 54, 72)
	cText    = wui.RGB(235, 237, 245)
	cMuted   = wui.RGB(140, 146, 168)
	cAccent  = wui.RGB(99, 102, 241)
	cAccent2 = wui.RGB(139, 92, 246)
	cCanvas  = wui.RGB(14, 15, 20)
)

type App struct {
	win   *wui.Window
	pb    *wui.PaintBox
	set   Settings
	doc   Doc
	scale float64

	tool    Tool
	color   [3]uint8
	width   int
	fill    bool
	live    *Ann
	items   []item
	hoverID string

	z          float64
	panX, panY int
	needFit    bool
	autoFit    bool
	cv         image.Rectangle // canvas rect from last paint

	mx, my      int
	panning     bool
	panLast     image.Point
	status      string
	statusUntil time.Time
	busy        bool
}

func main() {
	wui.EnableDPIAwareness()
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "--pin" {
		runPin(args[1])
		return
	}
	if !wui.SingleInstance("Snipme.Main.Instance") {
		return
	}
	a := &App{set: loadSettings(), color: palette[0], width: 4, z: 1, needFit: true}
	a.run(args)
}

func (a *App) S(n int) int { return int(float64(n)*a.scale + 0.5) }

func (a *App) msg(s string) {
	a.status = s
	a.statusUntil = time.Now().Add(6 * time.Second)
	a.pb.Paint()
}

func (a *App) run(args []string) {
	w := wui.NewWindow()
	a.win = w
	a.scale = 1
	w.SetTitle("Snipme")
	w.SetInnerSize(440, 92)
	w.SetMinSize(260, 90)
	w.SetCenterOnShow(true)
	w.SetBackground(cBg)
	w.SetTopMost(a.set.AlwaysOnTop)
	if img, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
		if ic, err := wui.NewIconFromImage(img); err == nil {
			w.SetIcon(ic)
		}
	}
	a.pb = wui.NewPaintBox()
	a.pb.SetBounds(0, 0, 440, 92)
	a.pb.SetAnchors(wui.AnchorMinAndMax, wui.AnchorMinAndMax)
	a.pb.SetOnPaint(a.paint)
	a.pb.SetOnMouseDown(a.mouseDown)
	a.pb.SetOnMouseUp(a.mouseUp)
	a.pb.SetOnMouseMove(a.mouseMove)
	a.pb.SetOnMouseWheel(a.wheel)
	a.pb.SetOnKeyDown(a.keyDown)
	w.Add(a.pb)
	w.SetOnResize(func() { a.pb.Paint() })

	sc := func(f func(), keys ...wui.Key) { w.SetShortcut(f, keys...) }
	sc(a.doUndo, wui.KeyControl, 'Z')
	sc(a.doRedo, wui.KeyControl, 'Y')
	sc(a.doRedo, wui.KeyControl, wui.KeyShift, 'Z')
	sc(a.doCopy, wui.KeyControl, 'C')
	sc(a.doSave, wui.KeyControl, 'S')
	sc(a.doSaveAs, wui.KeyControl, wui.KeyShift, 'S')
	sc(a.doOpen, wui.KeyControl, 'O')
	sc(a.doPaste, wui.KeyControl, 'V')
	sc(func() { a.startSnip(a.set.Mode) }, wui.KeyControl, 'N')
	sc(func() { a.applyTool(ToolRotate) }, wui.KeyControl, 'R')
	sc(func() { a.applyTool(ToolFlip) }, wui.KeyControl, 'H')
	sc(a.doPin, wui.KeyControl, 'P')

	w.SetOnShow(func() {
		a.scale = w.ScaleFactor()
		w.SetInnerSize(a.S(440), a.S(92))
		w.Center()
		w.SetDarkTitleBar(true)
		w.SetCloseToTray(a.set.CloseToTray)
		t := wui.NewTrayIcon()
		if img, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
			if ic, err := wui.NewIconFromImage(img); err == nil {
				t.SetIcon(ic)
			}
		}
		t.SetToolTip("Snipme — PrtScn to capture")
		m := wui.NewPopupMenu()
		for i, n := range modeNames {
			i := i
			m.Add(wui.NewMenuString("New snip: " + n).SetOnClick(func() { a.startSnip(i) }))
		}
		m.Add(wui.NewMenuSeparator())
		m.Add(wui.NewMenuString("Open Snipme").SetOnClick(func() { w.RestoreFromTray() }))
		m.Add(wui.NewMenuString("Quit").SetOnClick(func() { w.Quit() }))
		t.SetMenu(m)
		t.SetOnDoubleClick(func() { w.RestoreFromTray() })
		w.SetTrayIcon(t)
		w.RegisterHotKey(wui.ModNoRepeat, wui.KeySnapshot, func() { a.startSnip(a.set.Mode) })
		w.RegisterHotKey(wui.ModControl|wui.ModAlt|wui.ModNoRepeat, 'S', func() { a.startSnip(a.set.Mode) })
		a.pb.Focus()
		for _, ar := range args {
			if strings.HasPrefix(ar, "--snip=") {
				m := map[string]int{"rect": 0, "free": 1, "window": 2, "full": 3}
				if v, ok := m[strings.TrimPrefix(ar, "--snip=")]; ok {
					a.startSnip(v)
				}
			}
		}
	})
	w.Show()
}

// ---------- snipping ----------

func (a *App) startSnip(mode int) {
	if a.busy {
		return
	}
	a.busy = true
	a.set.Mode = mode
	delay := time.Duration(a.set.Delay) * time.Second
	a.win.SetState(wui.WindowMinimized)
	go func() {
		time.Sleep(delay + 350*time.Millisecond)
		a.win.Invoke(func() { a.doSnip(mode) })
	}()
}

func (a *App) doSnip(mode int) {
	defer func() { a.busy = false }()
	vx, vy, vw, vh := metric(76), metric(77), metric(78), metric(79)
	shot := wui.CaptureScreen(vx, vy, vw, vh)
	var img *image.RGBA
	if mode == 3 {
		img = shot
	} else {
		img = runOverlay(shot, vx, vy, &a.set.Mode)
	}
	a.win.RestoreFromTray()
	if img == nil {
		return
	}
	a.doc.fresh(img)
	a.needFit, a.autoFit = true, true
	a.live = nil
	a.fitWindow()
	a.set.save()
	note := "Snip captured"
	if a.set.AutoCopy {
		wui.SetClipboardImage(img)
		note += " · copied to clipboard"
	}
	if a.set.AutoSave {
		p := filepath.Join(a.set.SaveDir, "Snipme_"+time.Now().Format("2006-01-02_15-04-05")+".png")
		if err := saveImage(p, img); err == nil {
			a.doc.path = p
			note += " · saved to " + p
		}
	}
	a.msg(note)
}

// ---------- actions ----------

func (a *App) fitWindow() {
	if !a.doc.has() {
		return
	}
	S := a.S
	sw, sh := metric(0), metric(1)
	iw, ih := a.doc.base.Bounds().Dx(), a.doc.base.Bounds().Dy()
	W := iw + S(16)
	if W < S(560) {
		W = S(560)
	}
	if W > sw*9/10 {
		W = sw * 9 / 10
	}
	H := a.layoutBar(W) + ih + S(22) + S(16)
	if H > sh*88/100 {
		H = sh * 88 / 100
	}
	a.win.SetInnerSize(W, H)
	a.win.Center()
}

func (a *App) doUndo() { a.doc.Undo(); a.pb.Paint() }
func (a *App) doRedo() { a.doc.Redo(); a.pb.Paint() }

func (a *App) doCopy() {
	if !a.doc.has() {
		return
	}
	if wui.SetClipboardImage(a.doc.flatten()) {
		a.msg("Copied to clipboard")
	}
}

func (a *App) doSave() {
	if !a.doc.has() {
		return
	}
	if a.doc.path == "" {
		a.doSaveAs()
		return
	}
	if err := saveImage(a.doc.path, a.doc.flatten()); err != nil {
		a.msg("Save failed: " + err.Error())
		return
	}
	a.doc.dirty = false
	a.msg("Saved " + a.doc.path)
}

func (a *App) doSaveAs() {
	if !a.doc.has() {
		return
	}
	os.MkdirAll(a.set.SaveDir, 0o755)
	d := wui.NewFileSaveDialog()
	d.SetTitle("Save snip")
	d.SetInitialPath(a.set.SaveDir)
	d.AddFilter("PNG image", "png")
	d.AddFilter("JPEG image", "jpg", "jpeg")
	d.AddFilter("Bitmap", "bmp")
	d.SetAppendExt(true)
	ok, p := d.Execute(a.win)
	if !ok || p == "" {
		return
	}
	if filepath.Ext(p) == "" {
		p += ".png"
	}
	if err := saveImage(p, a.doc.flatten()); err != nil {
		a.msg("Save failed: " + err.Error())
		return
	}
	a.doc.path, a.doc.dirty = p, false
	a.msg("Saved " + p)
}

func (a *App) doOpen() {
	d := wui.NewFileOpenDialog()
	d.SetTitle("Open image")
	d.AddFilter("Images", "png", "jpg", "jpeg", "bmp", "gif")
	ok, p := d.ExecuteSingleSelection(a.win)
	if !ok {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		a.msg("Cannot open: " + err.Error())
		return
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		a.msg("Cannot read image: " + err.Error())
		return
	}
	a.doc.fresh(toRGBA(img))
	a.doc.path = p
	a.needFit, a.autoFit = true, true
	a.fitWindow()
	a.pb.Paint()
}

func (a *App) doPaste() {
	if img, ok := wui.ClipboardImage(); ok {
		a.doc.fresh(toRGBA(img))
		a.needFit, a.autoFit = true, true
		a.fitWindow()
		a.msg("Pasted image from clipboard")
	}
}

func (a *App) doPin() {
	if !a.doc.has() {
		return
	}
	p := filepath.Join(os.TempDir(), fmt.Sprintf("snipme_pin_%d.png", time.Now().UnixNano()))
	if err := saveImage(p, a.doc.flatten()); err != nil {
		return
	}
	exe, _ := os.Executable()
	if exec.Command(exe, "--pin", p).Start() == nil {
		a.msg("Pinned to screen · double-click or right-click it to close, wheel = opacity")
	}
}

func (a *App) applyTool(t Tool) {
	if !a.doc.has() {
		return
	}
	switch t {
	case ToolRotate:
		a.doc.replaceBase(rotate90)
	case ToolFlip:
		a.doc.replaceBase(flipH)
	}
	a.needFit, a.autoFit = true, true
	a.pb.Paint()
}

func (a *App) resizeDialog() {
	if !a.doc.has() {
		return
	}
	s, ok := wui.InputDialog("Resize image", "New size in percent (e.g. 50 or 200):", "100")
	if !ok {
		return
	}
	var pct float64
	if _, err := fmt.Sscan(strings.TrimSpace(s), &pct); err != nil || pct < 5 || pct > 800 {
		return
	}
	a.doc.replaceBase(func(src *image.RGBA) *image.RGBA {
		w, h := int(float64(src.Bounds().Dx())*pct/100), int(float64(src.Bounds().Dy())*pct/100)
		if w < 1 || h < 1 {
			return src
		}
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				fx, fy := (float64(x)+0.5)*float64(sw)/float64(w)-0.5, (float64(y)+0.5)*float64(sh)/float64(h)-0.5
				x0, y0 := clampI(int(math.Floor(fx)), 0, sw-1), clampI(int(math.Floor(fy)), 0, sh-1)
				x1, y1 := clampI(x0+1, 0, sw-1), clampI(y0+1, 0, sh-1)
				tx, ty := fx-math.Floor(fx), fy-math.Floor(fy)
				for k := 0; k < 3; k++ {
					v := (float64(src.Pix[src.PixOffset(x0, y0)+k])*(1-tx)+float64(src.Pix[src.PixOffset(x1, y0)+k])*tx)*(1-ty) +
						(float64(src.Pix[src.PixOffset(x0, y1)+k])*(1-tx)+float64(src.Pix[src.PixOffset(x1, y1)+k])*tx)*ty
					out.Pix[out.PixOffset(x, y)+k] = uint8(v)
				}
				out.Pix[out.PixOffset(x, y)+3] = 255
			}
		}
		return out
	})
	a.needFit, a.autoFit = true, true
	a.pb.Paint()
}

func (a *App) moreMenu() {
	m := wui.NewPopupMenu()
	toggle := func(label string, on bool, f func()) {
		it := wui.NewMenuString(label).SetOnClick(func() { f(); a.set.save(); a.pb.Paint() })
		it.SetChecked(on)
		m.Add(it)
	}
	item := func(label string, f func()) { m.Add(wui.NewMenuString(label).SetOnClick(f)) }
	item("Resize image…", a.resizeDialog)
	item("Flip vertical", func() {
		if a.doc.has() {
			a.doc.replaceBase(flipV)
			a.pb.Paint()
		}
	})
	item("Clear all annotations", func() {
		if a.doc.has() && len(a.doc.anns) > 0 {
			a.doc.push()
			a.doc.anns = nil
			a.pb.Paint()
		}
	})
	m.Add(wui.NewMenuSeparator())
	toggle("Copy snip to clipboard automatically", a.set.AutoCopy, func() { a.set.AutoCopy = !a.set.AutoCopy })
	toggle("Auto-save snips to Pictures\\Snipme", a.set.AutoSave, func() { a.set.AutoSave = !a.set.AutoSave })
	toggle("Keep running in tray when closed", a.set.CloseToTray, func() {
		a.set.CloseToTray = !a.set.CloseToTray
		a.win.SetCloseToTray(a.set.CloseToTray)
	})
	toggle("Always on top", a.set.AlwaysOnTop, func() {
		a.set.AlwaysOnTop = !a.set.AlwaysOnTop
		a.win.SetTopMost(a.set.AlwaysOnTop)
	})
	m.Add(wui.NewMenuSeparator())
	item("Open save folder", func() {
		os.MkdirAll(a.set.SaveDir, 0o755)
		exec.Command("explorer", a.set.SaveDir).Start()
	})
	item("Keyboard shortcuts…", func() {
		wui.MessageBoxInfo("Snipme shortcuts",
			"PrtScn / Ctrl+Alt+S  New snip (global)\nCtrl+N  New snip\nCtrl+Z / Ctrl+Y  Undo / Redo\nCtrl+C  Copy\nCtrl+S / Ctrl+Shift+S  Save / Save as\nCtrl+O  Open   Ctrl+V  Paste image\nCtrl+P  Pin to screen\nCtrl+R  Rotate   Ctrl+H  Flip\nP H L A R E T N B X D C Z I  Select tool\nCtrl+wheel  Zoom   wheel / right-drag  Pan\nEsc  Cancel snip")
	})
	m.ShowAtCursor(a.win)
}

// ---------- view helpers ----------

func (a *App) fit() {
	if !a.doc.has() || a.cv.Empty() {
		return
	}
	iw, ih := float64(a.doc.base.Bounds().Dx()), float64(a.doc.base.Bounds().Dy())
	pad := float64(a.S(48))
	z := math.Min((float64(a.cv.Dx())-pad)/iw, (float64(a.cv.Dy())-pad)/ih)
	if z > 1 {
		z = 1
	}
	if z < 0.02 {
		z = 0.02
	}
	a.z, a.panX, a.panY = z, 0, 0
	a.needFit = false
}

func (a *App) origin() (int, int) {
	iw, ih := float64(a.doc.base.Bounds().Dx())*a.z, float64(a.doc.base.Bounds().Dy())*a.z
	return a.cv.Min.X + a.cv.Dx()/2 + a.panX - int(iw/2), a.cv.Min.Y + a.cv.Dy()/2 + a.panY - int(ih/2)
}

func (a *App) toImg(x, y int) pt {
	ox, oy := a.origin()
	return pt{int(math.Floor(float64(x-ox) / a.z)), int(math.Floor(float64(y-oy) / a.z))}
}

func (a *App) zoomTo(nz float64, cx, cy int) {
	if !a.doc.has() {
		return
	}
	a.autoFit = false
	nz = math.Max(0.02, math.Min(6, nz))
	p := a.toImg(cx, cy)
	a.z = nz
	ox, oy := a.origin()
	// keep image point under cursor
	a.panX += cx - (ox + int(float64(p.X)*a.z))
	a.panY += cy - (oy + int(float64(p.Y)*a.z))
	a.pb.Paint()
}

// ---------- painting ----------

type item struct {
	id      string
	r       image.Rectangle
	icon    string
	label   string
	active  bool
	primary bool
	swatch  bool
	sep     bool
	tip     string
	noClick bool
}

var toolIcons = []string{"pencil", "highlighter", "slash-lg", "arrow-up-right", "square", "circle", "fonts", "1-circle-fill",
	"droplet-half", "grid-3x3-gap-fill", "square-fill", "crop", "eraser", "eyedropper", "arrow-repeat", "symmetry-vertical"}
var modeIcons = []string{"bounding-box", "bezier2", "window", "arrows-fullscreen"}

// layoutBar flows all toolbar groups into rows that wrap to the window width.
func (a *App) layoutBar(W int) int {
	S := a.S
	a.items = a.items[:0]
	bs, gap, margin := S(30), S(1), S(6)
	rowH := S(36)
	x, y := margin, S(3)
	rowStart := true
	type g struct{ items []item }
	var groups []g
	add := func(its ...item) { groups = append(groups, g{its}) }
	btn := func(id, ic, tip string) item { return item{id: id, icon: ic, tip: tip, r: image.Rect(0, 0, bs, bs)} }
	has := a.doc.has()

	newW := S(74)
	if W < S(330) {
		newW = bs
	}
	nw := item{id: "new", icon: "scissors", label: "New", primary: true, tip: "New snip (Ctrl+N / PrtScn)", r: image.Rect(0, 0, newW, bs)}
	if newW == bs {
		nw.label = ""
	}
	md := btn("mode", modeIcons[a.set.Mode], "Snip mode: "+modeNames[a.set.Mode])
	md.r = image.Rect(0, 0, bs+S(10), bs)
	dl := btn("delay", "clock", "Delay: click to change")
	dl.r = image.Rect(0, 0, bs, bs)
	if a.set.Delay > 0 {
		dl.label = itoa(a.set.Delay) + "s"
		dl.r = image.Rect(0, 0, bs+S(18), bs)
	}
	add(nw, md, dl)
	grpB := []item{btn("open", "folder2-open", "Open image (Ctrl+O)"), btn("paste", "clipboard-plus", "Paste image (Ctrl+V)")}
	if !has {
		grpB = append(grpB, btn("more", "three-dots", "Settings & more"))
	}
	add(grpB...)
	if has {
		undo, redo := btn("undo", "arrow-counterclockwise", "Undo (Ctrl+Z)"), btn("redo", "arrow-clockwise", "Redo (Ctrl+Y)")
		add(undo, redo)
		var tl []item
		for i := range toolNames {
			it := btn(fmt.Sprint("tool", i), toolIcons[i], toolNames[i])
			it.active = Tool(i) == a.tool && i < int(ToolRotate)
			tl = append(tl, it)
		}
		add(tl...)
		// color
		fullW := len(palette)*S(19) + S(8)
		if fullW+S(2)*bs < W-2*margin-S(60) {
			var cs []item
			for i, p := range palette {
				cs = append(cs, item{id: fmt.Sprint("col", i), swatch: true, active: p == a.color, r: image.Rect(0, 0, S(19), bs), tip: "Color"})
			}
			cs = append(cs, btn("colcustom", "plus-lg", "Custom color…"))
			add(cs...)
		} else {
			sw := item{id: "colcustom", swatch: true, active: true, r: image.Rect(0, 0, bs, bs), tip: "Color…"}
			add(sw)
		}
		sz := btn("sizepop", "dash-lg", "Line size / text size")
		sz.label = itoa(a.width)
		sz.r = image.Rect(0, 0, bs+S(16), bs)
		fl := btn("fill", "paint-bucket", "Filled shapes")
		fl.active = a.fill
		add(sz, fl)
		add(btn("zout", "zoom-out", "Zoom out"), item{id: "zlabel", label: fmt.Sprintf("%d%%", int(a.z*100+0.5)), r: image.Rect(0, 0, S(46), bs), noClick: true},
			btn("zin", "zoom-in", "Zoom in"), btn("fit", "aspect-ratio", "Fit to window"))
		add(btn("copy", "copy", "Copy (Ctrl+C)"), btn("save", "floppy", "Save (Ctrl+S)"), btn("saveas", "download", "Save as… (Ctrl+Shift+S)"),
			btn("pin", "pin-angle", "Pin to screen (Ctrl+P)"), btn("more", "three-dots", "Settings & more"))
	}
	for _, gr := range groups {
		gw := 0
		for _, it := range gr.items {
			gw += it.r.Dx() + gap
		}
		gw -= gap
		if !rowStart && x+gw > W-margin {
			x = margin
			y += rowH
			rowStart = true
		}
		if !rowStart {
			a.items = append(a.items, item{sep: true, r: image.Rect(x-S(5), y+S(7), x-S(4), y+bs-S(3))})
		}
		for _, it := range gr.items {
			w := it.r.Dx()
			it.r = image.Rect(x, y, x+w, y+bs)
			a.items = append(a.items, it)
			x += w + gap
		}
		x += S(9)
		rowStart = false
	}
	return y + rowH
}

func (a *App) paint(c *wui.Canvas) {
	a.scale = a.win.ScaleFactor()
	W, H := c.Size()
	S := a.S
	stH := 0
	if a.doc.has() {
		stH = S(22)
	}
	barH := a.layoutBar(W)
	a.cv = image.Rect(0, barH, W, H-stH)
	if a.needFit || a.autoFit {
		a.fit()
	}
	c.Clear(cBg)

	c.FillRect(a.cv.Min.X, a.cv.Min.Y, a.cv.Dx(), a.cv.Dy(), cCanvas)
	if a.doc.has() {
		ox, oy := a.origin()
		iw, ih := int(float64(a.doc.base.Bounds().Dx())*a.z), int(float64(a.doc.base.Bounds().Dy())*a.z)
		c.PushDrawRegion(a.cv.Min.X, a.cv.Min.Y, a.cv.Dx(), a.cv.Dy())
		a.shade(c, ox+S(3), oy+S(5), iw, ih, 90)
		a.doc.drawAll(c, ox, oy, a.z, a.live)
		c.SetStroke(wui.Stroke{Width: 1})
		c.DrawRoundRect(ox-1, oy-1, iw+2, ih+2, 0, wui.RGB(70, 72, 92))
		c.SetStroke(wui.Stroke{})
		if a.live != nil && a.live.Kind == ToolCrop {
			x, y, w, h := normRect(a.live.A, a.live.B)
			a.shade(c, ox, oy, iw, int(float64(y)*a.z), 140)
			a.shade(c, ox, oy+int(float64(y+h)*a.z), iw, ih-int(float64(y+h)*a.z), 140)
			a.shade(c, ox, oy+int(float64(y)*a.z), int(float64(x)*a.z), int(float64(h)*a.z), 140)
			a.shade(c, ox+int(float64(x+w)*a.z), oy+int(float64(y)*a.z), iw-int(float64(x+w)*a.z), int(float64(h)*a.z), 140)
			c.SetStroke(wui.Stroke{Width: 2, Style: wui.LineDash})
			c.DrawRoundRect(ox+int(float64(x)*a.z), oy+int(float64(y)*a.z), int(float64(w)*a.z), int(float64(h)*a.z), 0, wui.RGB(255, 255, 255))
			c.SetStroke(wui.Stroke{})
		}
		c.PopDrawRegion()
	} else {
		c.SetFont(fontFor(S(13), false))
		msg := "Press PrtScn or click New to take a snip"
		if W < S(360) {
			msg = "Press PrtScn to snip"
		}
		if time.Now().Before(a.statusUntil) {
			msg = a.status
		}
		c.TextRectFormat(0, a.cv.Min.Y, W, a.cv.Dy(), msg, wui.FormatCenter, cMuted)
	}

	// toolbar
	c.FillRect(0, 0, W, barH, cPanel)
	c.FillRect(0, barH-1, W, 1, wui.RGB(50, 52, 70))
	for _, it := range a.items {
		if it.sep {
			c.FillRect(it.r.Min.X, it.r.Min.Y, 1, it.r.Dy(), wui.RGB(60, 62, 82))
			continue
		}
		r := it.r
		hov := a.hoverID == it.id && !it.noClick
		fg := cText
		switch {
		case it.primary:
			red := wui.RGB(244, 67, 54)
			if hov {
				red = wui.RGB(229, 57, 53)
			}
			drawRR(c, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), S(7), &red, red, 0)
			fg = wui.RGB(255, 255, 255)
		case it.swatch:
			d := S(14)
			cx, cy := r.Min.X+r.Dx()/2-d/2, r.Min.Y+r.Dy()/2-d/2
			var cc [3]uint8 = a.color
			if len(it.id) > 3 && it.id != "colcustom" {
				var n int
				fmt.Sscan(it.id[3:], &n)
				cc = palette[n]
			}
			fc := col(cc)
			drawRR(c, cx, cy, d, d, d/2, &fc, wui.RGB(110, 112, 135), 1)
			if it.active && it.id != "colcustom" {
				drawRR(c, cx-S(3), cy-S(3), d+S(6), d+S(6), (d+S(6))/2, nil, wui.RGB(255, 255, 255), 2)
			}
			continue
		case it.active:
			drawRR(c, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), S(7), &cAccent, cAccent, 0)
			fg = wui.RGB(255, 255, 255)
		case hov:
			drawRR(c, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), S(7), &cHover, cHover, 0)
		}
		isz := S(16)
		if it.icon != "" {
			ix := r.Min.X + (r.Dx()-isz)/2
			if it.label != "" {
				ix = r.Min.X + S(9)
				if it.primary {
					ix = r.Min.X + S(10)
				}
				if it.id == "mode" || it.id == "delay" || it.id == "sizepop" {
					ix = r.Min.X + S(7)
				}
			}
			drawIcon(c, it.icon, ix, r.Min.Y+(r.Dy()-isz)/2, isz, fg)
		}
		if it.label != "" {
			c.SetFont(fontFor(S(12), it.primary))
			lx := r.Min.X + S(10) + isz + S(8)
			if it.icon == "" {
				lx = r.Min.X
			}
			if it.icon == "" {
				c.TextRectFormat(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), it.label, wui.FormatCenter, cMuted)
			} else {
				c.TextRectFormat(lx-S(4), r.Min.Y, r.Max.X-lx, r.Dy(), it.label, wui.FormatCenterLeft, fg)
			}
		}
		if it.id == "mode" {
			drawIcon(c, "chevron-down", r.Max.X-S(13), r.Min.Y+(r.Dy()-S(8))/2, S(8), cMuted)
		}
	}

	// status bar
	c.FillRect(0, H-stH, W, stH, cPanel)
	c.SetFont(fontFor(S(12), false))
	msg := ""
	if time.Now().Before(a.statusUntil) {
		msg = a.status
	} else if a.doc.has() {
		msg = toolNames[a.tool]
	}
	c.TextRect(S(12), H-stH+S(5), W-S(12), stH, msg, cMuted)
	if a.doc.has() && W > S(560) {
		p := a.toImg(a.mx, a.my)
		info := fmt.Sprintf("%d × %d px", a.doc.base.Bounds().Dx(), a.doc.base.Bounds().Dy())
		if p.X >= 0 && p.Y >= 0 && p.X < a.doc.base.Bounds().Dx() && p.Y < a.doc.base.Bounds().Dy() {
			px := a.doc.base.RGBAAt(p.X, p.Y)
			info = fmt.Sprintf("%d, %d   #%02X%02X%02X   ", p.X, p.Y, px.R, px.G, px.B) + info
		}
		tw, _ := c.TextExtent(info)
		c.TextOut(W-tw-S(12), H-stH+S(5), info, cMuted)
	}

	// tooltip
	if a.hoverID != "" {
		for _, it := range a.items {
			if it.id == a.hoverID && it.tip != "" && !it.sep {
				c.SetFont(fontFor(S(12), false))
				tw, th := c.TextExtent(it.tip)
				tx := it.r.Min.X
				if tx+tw+S(16) > W {
					tx = W - tw - S(16)
				}
				ty := it.r.Max.Y + S(4)
				tb := wui.RGB(10, 10, 14)
				drawRR(c, tx, ty, tw+S(14), th+S(8), S(6), &tb, tb, 0)
				c.TextOut(tx+S(7), ty+S(4), it.tip, cText)
				break
			}
		}
	}
}

// ---------- input ----------

func (a *App) hitAt(x, y int) string {
	p := image.Pt(x, y)
	for _, it := range a.items {
		if !it.sep && !it.noClick && p.In(it.r) {
			return it.id
		}
	}
	return ""
}

func (a *App) click(id string) {
	switch {
	case id == "new":
		a.startSnip(a.set.Mode)
	case strings.HasPrefix(id, "mode"):
		var n int
		fmt.Sscan(id[4:], &n)
		a.set.Mode = n
		a.set.save()
	case id == "mode":
		m := wui.NewPopupMenu()
		for i, n := range modeNames {
			i := i
			it := wui.NewMenuString(n).SetOnClick(func() { a.set.Mode = i; a.set.save(); a.pb.Paint() })
			it.SetChecked(i == a.set.Mode)
			m.Add(it)
		}
		m.ShowAtCursor(a.win)
	case id == "delay":
		m := wui.NewPopupMenu()
		for _, d := range delays {
			d := d
			l := "No delay"
			if d > 0 {
				l = itoa(d) + " seconds"
			}
			it := wui.NewMenuString(l).SetOnClick(func() { a.set.Delay = d; a.set.save(); a.pb.Paint() })
			it.SetChecked(d == a.set.Delay)
			m.Add(it)
		}
		m.ShowAtCursor(a.win)
	case id == "sizepop":
		m := wui.NewPopupMenu()
		for _, v := range []int{1, 2, 3, 4, 6, 8, 12, 16, 24} {
			v := v
			it := wui.NewMenuString("Size " + itoa(v)).SetOnClick(func() { a.width = v; a.pb.Paint() })
			it.SetChecked(v == a.width)
			m.Add(it)
		}
		m.ShowAtCursor(a.win)
	case id == "open":
		a.doOpen()
	case id == "paste":
		a.doPaste()
	case id == "undo":
		a.doc.Undo()
	case id == "redo":
		a.doc.Redo()
	case id == "copy":
		a.doCopy()
	case id == "save":
		a.doSave()
	case id == "saveas":
		a.doSaveAs()
	case id == "pin":
		a.doPin()
	case id == "more":
		a.moreMenu()
	case strings.HasPrefix(id, "tool"):
		var n int
		fmt.Sscan(id[4:], &n)
		if Tool(n) == ToolRotate || Tool(n) == ToolFlip {
			a.applyTool(Tool(n))
		} else {
			a.tool = Tool(n)
		}
	case strings.HasPrefix(id, "col") && id != "colcustom":
		var n int
		fmt.Sscan(id[3:], &n)
		a.color = palette[n]
	case id == "colcustom":
		d := wui.NewColorDialog()
		d.SetColor(col(a.color))
		if d.Execute(a.win) {
			v := uint32(d.Color())
			a.color = [3]uint8{uint8(v), uint8(v >> 8), uint8(v >> 16)}
		}
	case id == "fill":
		a.fill = !a.fill
	case id == "zin":
		a.zoomTo(a.z*1.25, a.cv.Min.X+a.cv.Dx()/2, a.cv.Min.Y+a.cv.Dy()/2)
	case id == "zout":
		a.zoomTo(a.z/1.25, a.cv.Min.X+a.cv.Dx()/2, a.cv.Min.Y+a.cv.Dy()/2)
	case id == "fit":
		a.needFit, a.autoFit = true, true
	}
	a.pb.Paint()
}

func (a *App) mouseDown(x, y int, b wui.MouseButton) {
	a.pb.Focus()
	if b != wui.MouseButtonLeft {
		a.panning, a.panLast = true, image.Pt(x, y)
		return
	}
	if id := a.hitAt(x, y); id != "" {
		a.click(id)
		return
	}
	if !a.doc.has() || !image.Pt(x, y).In(a.cv) {
		return
	}
	p := a.toImg(x, y)
	d := &a.doc
	switch a.tool {
	case ToolPicker:
		bw, bh := d.base.Bounds().Dx(), d.base.Bounds().Dy()
		if p.X >= 0 && p.Y >= 0 && p.X < bw && p.Y < bh {
			px := d.base.RGBAAt(p.X, p.Y)
			a.color = [3]uint8{px.R, px.G, px.B}
			hex := fmt.Sprintf("#%02X%02X%02X", px.R, px.G, px.B)
			wui.SetClipboardText(hex)
			a.msg("Picked " + hex + " (copied to clipboard)")
		}
	case ToolEraser:
		for i := len(d.anns) - 1; i >= 0; i-- {
			if d.anns[i].hit(p.X, p.Y, 6/a.z) {
				d.push()
				d.anns = append(append([]Ann(nil), d.anns[:i]...), d.anns[i+1:]...)
				break
			}
		}
	case ToolText:
		s, ok := wui.InputDialog("Add text", "Text:", "")
		if ok && s != "" {
			d.push()
			d.anns = append(d.anns, Ann{Kind: ToolText, A: p, Col: a.color, W: a.width, Text: s})
		}
	case ToolStep:
		n := 1
		for _, an := range d.anns {
			if an.Kind == ToolStep {
				n++
			}
		}
		d.push()
		d.anns = append(d.anns, Ann{Kind: ToolStep, A: p, Col: a.color, W: a.width, N: n})
	default:
		a.live = &Ann{Kind: a.tool, A: p, B: p, Pts: []pt{p}, Col: a.color, W: a.width, Fill: a.fill}
		if a.tool == ToolHighlighter {
			a.live.W = a.width
		}
	}
	a.pb.Paint()
}

func (a *App) mouseMove(x, y int) {
	a.mx, a.my = x, y
	if a.panning {
		a.autoFit = false
		a.panX += x - a.panLast.X
		a.panY += y - a.panLast.Y
		a.panLast = image.Pt(x, y)
	} else if a.live != nil {
		p := a.toImg(x, y)
		a.live.B = p
		if a.live.Kind == ToolPen {
			a.live.Pts = append(a.live.Pts, p)
		}
		if a.tool == ToolLine || a.tool == ToolArrow {
			if shiftDown() {
				dx, dy := absI(p.X-a.live.A.X), absI(p.Y-a.live.A.Y)
				if dx > dy*2 {
					a.live.B.Y = a.live.A.Y
				} else if dy > dx*2 {
					a.live.B.X = a.live.A.X
				}
			}
		}
	}
	a.hoverID = a.hitAt(x, y)
	a.pb.Paint()
}

func (a *App) mouseUp(x, y int, b wui.MouseButton) {
	if a.panning {
		a.panning = false
		return
	}
	l := a.live
	if l == nil {
		return
	}
	a.live = nil
	d := &a.doc
	_, _, w, h := normRect(l.A, l.B)
	switch l.Kind {
	case ToolPen:
		d.push()
		d.anns = append(d.anns, *l)
	case ToolLine, ToolArrow:
		if w+h > 2 {
			d.push()
			d.anns = append(d.anns, *l)
		}
	case ToolCrop:
		if w > 3 && h > 3 {
			bw, bh := d.base.Bounds().Dx(), d.base.Bounds().Dy()
			rx, ry, rw, rh := normRect(l.A, l.B)
			x0, y0 := clampI(rx, 0, bw-1), clampI(ry, 0, bh-1)
			x1, y1 := clampI(rx+rw, 1, bw), clampI(ry+rh, 1, bh)
			if x1-x0 > 1 && y1-y0 > 1 {
				d.replaceBase(func(src *image.RGBA) *image.RGBA { return cropRGBA(src, x0, y0, x1-x0, y1-y0) })
				a.needFit, a.autoFit = true, true
				a.msg(fmt.Sprintf("Cropped to %d × %d", x1-x0, y1-y0))
			}
		}
	default:
		if w > 2 && h > 2 {
			if l.Kind == ToolBlur || l.Kind == ToolPixelate {
				reg := d.region(l.A, l.B)
				if reg == nil {
					break
				}
				if l.Kind == ToolBlur {
					r := clampI(minI(reg.Bounds().Dx(), reg.Bounds().Dy())/6, 4, 24)
					reg = boxBlur(reg, r)
				} else {
					reg = pixelate(reg, clampI(minI(reg.Bounds().Dx(), reg.Bounds().Dy())/8, 6, 28))
				}
				l.Region = wui.NewImage(reg)
			}
			d.push()
			d.anns = append(d.anns, *l)
		}
	}
	a.pb.Paint()
}

func minI(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (a *App) wheel(x, y int, delta float64) {
	if !a.doc.has() {
		return
	}
	if ctrlDown() {
		f := 1.15
		if delta < 0 {
			f = 1 / 1.15
		}
		a.zoomTo(a.z*f, x, y)
		return
	}
	if shiftDown() {
		a.autoFit = false
		a.panX += int(delta * 60)
	} else {
		a.autoFit = false
		a.panY += int(delta * 60)
	}
	a.pb.Paint()
}

func (a *App) keyDown(key int) {
	if ctrlDown() {
		return
	}
	m := map[int]Tool{'P': ToolPen, 'H': ToolHighlighter, 'L': ToolLine, 'A': ToolArrow, 'R': ToolRect, 'E': ToolEllipse,
		'T': ToolText, 'N': ToolStep, 'B': ToolBlur, 'X': ToolPixelate, 'D': ToolRedact, 'C': ToolCrop, 'Z': ToolEraser, 'I': ToolPicker}
	if t, ok := m[key]; ok {
		a.tool = t
		a.pb.Paint()
	}
	if key == wui.KeyDelete && len(a.doc.anns) > 0 {
		a.doc.push()
		a.doc.anns = a.doc.anns[:len(a.doc.anns)-1]
		a.pb.Paint()
	}
}

func keyState(vk uintptr) bool {
	r, _, _ := user32.NewProc("GetAsyncKeyState").Call(vk)
	return r&0x8000 != 0
}
func shiftDown() bool { return keyState(0x10) }
func ctrlDown() bool  { return keyState(0x11) }

// ---------- pin window (separate process) ----------

func runPin(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	img0, _, err := image.Decode(f)
	f.Close()
	defer os.Remove(path)
	if err != nil {
		return
	}
	img := wui.NewImage(img0)
	iw, ih := img0.Bounds().Dx(), img0.Bounds().Dy()
	sw, sh := metric(0)*8/10, metric(1)*8/10
	w, h := iw, ih
	if w > sw || h > sh {
		k := math.Min(float64(sw)/float64(w), float64(sh)/float64(h))
		w, h = int(float64(w)*k), int(float64(h)*k)
	}
	win := wui.NewWindow()
	win.SetHeadless(true)
	win.SetTopMost(true)
	win.SetResizable(false)
	win.SetBounds(60, 60, w, h)
	win.SetShowInTaskbar(false)
	alpha := 255
	pb := wui.NewPaintBox()
	pb.SetBounds(0, 0, w, h)
	pb.SetOnPaint(func(c *wui.Canvas) {
		if w == iw {
			c.DrawImage(img, wui.Rect(0, 0, iw, ih), 0, 0)
		} else {
			c.DrawImageScaled(img, wui.Rect(0, 0, iw, ih), wui.Rect(0, 0, w, h))
		}
		c.SetStroke(wui.Stroke{Width: 2})
		c.DrawRoundRect(0, 0, w, h, 0, wui.RGB(129, 140, 248))
	})
	pb.SetOnMouseDown(func(x, y int, b wui.MouseButton) {
		if b == wui.MouseButtonRight {
			win.Close()
			return
		}
		pReleaseCapture.Call()
		pSendMessage.Call(win.Handle(), 0xA1, 2, 0)
	})
	pb.SetOnDoubleClick(func(x, y int, b wui.MouseButton) { win.Close() })
	pb.SetOnMouseWheel(func(x, y int, d float64) {
		alpha = clampI(alpha+int(d*25), 40, 255)
		win.SetAlpha(uint8(alpha))
	})
	win.Add(pb)
	win.SetShortcut(win.Close, wui.KeyEscape)
	win.Show()
}

// shade darkens a rectangle, clipped to the visible canvas (keeps bitmaps small when zoomed in).
func (a *App) shade(c *wui.Canvas, x, y, w, h int, alpha uint8) {
	r := image.Rect(x, y, x+w, y+h).Intersect(a.cv)
	if r.Empty() {
		return
	}
	c.FillRectAlpha(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), wui.RGB(0, 0, 0), alpha)
}
