package wui

import (
	"errors"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/2dprototype/wui/w32"
)

// ShowOverlay is Show() for a second top level window: it runs a nested
// message loop and returns when the window is closed.
func (w *Window) ShowOverlay() error {
	if w.handle != 0 {
		return errors.New("wui.Window.Show: window already visible")
	}

	windows.push(w)
	defer windows.pop()

	runtime.LockOSThread()
	if !w.showConsole {
		hideConsoleWindow()
	}
	setManifest()

	class := w32.WNDCLASSEX{
		Background: w32.CreateSolidBrush(uint32(w.background)),
		WndProc:    syscall.NewCallback(w.onMsg),
		Cursor:     w.cursor.handle,
		ClassName:  syscall.StringToUTF16Ptr(w.className),
	}
	atom := w32.RegisterClassEx(&class)
	if atom == 0 {
		return errors.New("wui.Window.Show: RegisterClassEx failed")
	}
	defer w32.UnregisterClassAtom(atom, w32.GetModuleHandle(""))

	// We remember the desired state, the window setup will make a WM_SIZE
	// message with a restored window state arrive before we call ShowWindow.
	state := w.state

	window := w32.CreateWindowEx(
		w.extendedStyle(),
		syscall.StringToUTF16Ptr(w.className),
		syscall.StringToUTF16Ptr(w.title),
		w.style(),
		w.x, w.y, w.width, w.height,
		0, 0, 0, nil,
	)
	if window == 0 {
		return errors.New("wui.Window.Show: CreateWindowEx failed")
	}
	w.handle = window
	w.applyLayered()
	if w.hidesCloseButton {
		w32.EnableMenuItem(
			w32.GetSystemMenu(w.handle, false),
			w32.SC_CLOSE,
			w32.MF_BYCOMMAND|w32.MF_DISABLED|w32.MF_GRAYED,
		)
	}

	w.updateAccelerators()
	w.lastInnerWidth, w.lastInnerHeight = w.InnerSize()
	initCommonControls()
	w.createContents()
	w.applyIcon()
	w.startTimers()
	w.extAfterCreate()
	if w.centerOnShow {
		w.Center()
	}
	w32.ShowWindow(window, state.toCmd())
	w.readBounds()
	if w.onShow != nil {
		w.onShow()
	}

	var msg w32.MSG
	for w32.GetMessage(&msg, 0, 0, 0) != 0 {
		if !w.interceptMessage(&msg) {
			if w.accelTable == 0 || !w32.TranslateAccelerator(w.handle, w.accelTable, &msg) {
				w32.TranslateMessage(&msg)
				w32.DispatchMessage(&msg)
			}
		}
	}

	w.destroy()

	return nil
}


// RenderOffscreen draws with f on an off-screen canvas and returns the pixels.
func RenderOffscreen(width, height int, f func(c *Canvas)) *image.RGBA {
	var bmp w32.BITMAPINFO
	bmp.BmiHeader.BiSize = uint32(unsafe.Sizeof(bmp.BmiHeader))
	bmp.BmiHeader.BiWidth = int32(width)
	bmp.BmiHeader.BiHeight = -int32(height)
	bmp.BmiHeader.BiPlanes = 1
	bmp.BmiHeader.BiBitCount = 32
	bmp.BmiHeader.BiCompression = w32.BI_RGB
	var bits unsafe.Pointer
	hbm := w32.CreateDIBSection(0, &bmp, 0, &bits, 0, 0)
	dc := w32.CreateCompatibleDC(0)
	old := w32.SelectObject(dc, w32.HGDIOBJ(hbm))
	c := &Canvas{hdc: dc, width: width, height: height}
	f(c)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	src := unsafe.Slice((*byte)(bits), width*height*4)
	for i := 0; i < len(src); i += 4 {
		out.Pix[i] = src[i+2]
		out.Pix[i+1] = src[i+1]
		out.Pix[i+2] = src[i]
		out.Pix[i+3] = 255
	}
	w32.SelectObject(dc, old)
	w32.DeleteDC(dc)
	w32.DeleteObject(w32.HGDIOBJ(hbm))
	return out
}

// CaptureScreen copies a rectangle of the virtual screen.
func CaptureScreen(x, y, width, height int) *image.RGBA {
	return RenderOffscreenFrom(x, y, width, height)
}

func RenderOffscreenFrom(x, y, width, height int) *image.RGBA {
	var bmp w32.BITMAPINFO
	bmp.BmiHeader.BiSize = uint32(unsafe.Sizeof(bmp.BmiHeader))
	bmp.BmiHeader.BiWidth = int32(width)
	bmp.BmiHeader.BiHeight = -int32(height)
	bmp.BmiHeader.BiPlanes = 1
	bmp.BmiHeader.BiBitCount = 32
	bmp.BmiHeader.BiCompression = w32.BI_RGB
	screen := w32.GetDC(0)
	var bits unsafe.Pointer
	hbm := w32.CreateDIBSection(screen, &bmp, 0, &bits, 0, 0)
	dc := w32.CreateCompatibleDC(screen)
	old := w32.SelectObject(dc, w32.HGDIOBJ(hbm))
	w32.BitBlt(dc, 0, 0, width, height, screen, x, y, w32.SRCCOPY|0x40000000)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	src := unsafe.Slice((*byte)(bits), width*height*4)
	for i := 0; i < len(src); i += 4 {
		out.Pix[i] = src[i+2]
		out.Pix[i+1] = src[i+1]
		out.Pix[i+2] = src[i]
		out.Pix[i+3] = 255
	}
	w32.SelectObject(dc, old)
	w32.DeleteDC(dc)
	w32.DeleteObject(w32.HGDIOBJ(hbm))
	w32.ReleaseDC(0, screen)
	return out
}

var _ = errors.New
var _ = runtime.GOOS
var _ = syscall.Errno(0)
