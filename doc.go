package main

import (
	"image"

	"github.com/2dprototype/wui"
)

// Doc is the image being edited plus its annotations and history.
type Doc struct {
	base       *image.RGBA
	img        *wui.Image
	anns       []Ann
	undo, redo []snap
	dirty      bool
	path       string
}

func (d *Doc) has() bool { return d.base != nil }

func (d *Doc) cur() snap { return snap{d.base, d.img, append([]Ann(nil), d.anns...)} }

func (d *Doc) push() {
	d.undo = append(d.undo, d.cur())
	if len(d.undo) > 80 {
		d.undo = d.undo[1:]
	}
	d.redo = nil
	d.dirty = true
}

func (d *Doc) restore(s snap) { d.base, d.img, d.anns = s.base, s.img, s.anns }

func (d *Doc) Undo() {
	if len(d.undo) == 0 {
		return
	}
	d.redo = append(d.redo, d.cur())
	d.restore(d.undo[len(d.undo)-1])
	d.undo = d.undo[:len(d.undo)-1]
}

func (d *Doc) Redo() {
	if len(d.redo) == 0 {
		return
	}
	d.undo = append(d.undo, d.cur())
	d.restore(d.redo[len(d.redo)-1])
	d.redo = d.redo[:len(d.redo)-1]
}

func (d *Doc) set(img *image.RGBA) {
	d.base = img
	d.img = wui.NewImage(img)
}

func (d *Doc) fresh(img *image.RGBA) {
	d.set(img)
	d.anns, d.undo, d.redo = nil, nil, nil
	d.dirty, d.path = false, ""
}

// flatten renders the image with all annotations burned in.
func (d *Doc) flatten() *image.RGBA {
	w, h := d.base.Bounds().Dx(), d.base.Bounds().Dy()
	return wui.RenderOffscreen(w, h, func(c *wui.Canvas) { d.drawAll(c, 0, 0, 1, nil) })
}

// replaceBase burns annotations in, applies f and makes the result the new base.
func (d *Doc) replaceBase(f func(*image.RGBA) *image.RGBA) {
	flat := d.flatten()
	d.push()
	d.set(f(flat))
	d.anns = nil
}

func (d *Doc) region(a, b pt) *image.RGBA {
	x, y, w, h := normRect(a, b)
	bw, bh := d.base.Bounds().Dx(), d.base.Bounds().Dy()
	x0, y0 := clampI(x, 0, bw), clampI(y, 0, bh)
	x1, y1 := clampI(x+w, 0, bw), clampI(y+h, 0, bh)
	if x1-x0 < 1 || y1-y0 < 1 {
		return nil
	}
	return cropRGBA(d.base, x0, y0, x1-x0, y1-y0)
}
