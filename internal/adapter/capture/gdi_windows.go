//go:build windows

package capture

import (
	"syscall"
	"time"
	"unsafe"

	"ghostwire/internal/domain"
	"ghostwire/internal/domain/screen"
	"ghostwire/internal/port"
)

var (
	moduser32 = syscall.NewLazyDLL("user32.dll")
	modgdi32  = syscall.NewLazyDLL("gdi32.dll")

	procGetSystemMetrics    = moduser32.NewProc("GetSystemMetrics")
	procGetDC               = moduser32.NewProc("GetDC")
	procReleaseDC           = moduser32.NewProc("ReleaseDC")
	procEnumDisplayMonitors = moduser32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW     = moduser32.NewProc("GetMonitorInfoW")

	procCreateCompatibleDC = modgdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = modgdi32.NewProc("DeleteDC")
	procCreateDIBSection   = modgdi32.NewProc("CreateDIBSection")
	procSelectObject       = modgdi32.NewProc("SelectObject")
	procDeleteObject       = modgdi32.NewProc("DeleteObject")
	procBitBlt             = modgdi32.NewProc("BitBlt")
	procStretchBlt         = modgdi32.NewProc("StretchBlt")
	procSetStretchBltMode  = modgdi32.NewProc("SetStretchBltMode")
	procGdiFlush           = modgdi32.NewProc("GdiFlush")
)

const (
	smCxScreen = 0
	smCyScreen = 1

	dibRGBColors = 0

	biBitCount   = 32
	biCompressRL = 0

	srcCopy = 0x00CC0020

	halftone = 4
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type GdiCapturer struct {
	maxWidth  int
	monitor   int
	started   bool
	screenW   int
	screenH   int
	originX   int
	originY   int
	frameW    int
	frameH    int
	buffers   [][]byte
	activeBuf int

	screenDC uintptr
	memDC    uintptr
	dib      uintptr
	oldObj   uintptr
	dibBits  unsafe.Pointer
	bitmapW  int
	bitmapH  int
}

func NewGdiCapturer() *GdiCapturer {
	return &GdiCapturer{}
}

func (c *GdiCapturer) Start(opts port.CaptureOptions) error {
	c.maxWidth = opts.MaxWidth
	c.monitor = opts.Monitor
	c.started = true
	if err := c.ensureTargets(); err != nil {
		return err
	}
	return c.ensureGdi()
}

func (c *GdiCapturer) Bounds() screen.ScreenSize {
	return screen.ScreenSize{Width: c.screenW, Height: c.screenH}
}

func (c *GdiCapturer) Grab() screen.ScreenFrame {
	if !c.started {
		panic(domain.NewError(domain.ErrInternal, "capturer has not been started"))
	}
	if err := c.ensureTargets(); err != nil {
		panic(err)
	}
	if err := c.ensureGdi(); err != nil {
		panic(err)
	}

	if c.blitToDib() {
		c.copyDibToBuffer()
	}

	buf := c.buffers[c.activeBuf]
	c.activeBuf = 1 - c.activeBuf
	return screen.ScreenFrame{
		Width:       c.frameW,
		Height:      c.frameH,
		Format:      "bgra8",
		TimestampMs: uint64(time.Now().UnixMilli()),
		Data:        buf,
	}
}

func (c *GdiCapturer) Close() error {
	c.releaseGdi()
	c.started = false
	c.buffers = nil
	return nil
}

func (c *GdiCapturer) ensureTargets() error {
	c.refreshScreenSize()
	w, h := c.targetSize()
	if c.frameW == w && c.frameH == h && c.buffers != nil {
		return nil
	}
	c.frameW = w
	c.frameH = h
	size := w * h * 4
	c.buffers = [][]byte{make([]byte, size), make([]byte, size)}
	c.activeBuf = 0
	return nil
}

func (c *GdiCapturer) ensureGdi() error {
	c.refreshScreenSize()
	if c.screenDC == 0 {
		dc, _, _ := procGetDC.Call(0)
		if dc == 0 {
			return domain.NewError(domain.ErrInternal, "capture: failed to acquire screen DC")
		}
		c.screenDC = dc
	}
	if c.memDC == 0 {
		dc, _, _ := procCreateCompatibleDC.Call(c.screenDC)
		if dc == 0 {
			return domain.NewError(domain.ErrInternal, "capture: failed to create memory DC")
		}
		c.memDC = dc
	}
	if c.dib == 0 || c.bitmapW != c.frameW || c.bitmapH != c.frameH {
		c.releaseBitmap()
		if err := c.createBitmap(); err != nil {
			return err
		}
	}
	return nil
}

func (c *GdiCapturer) createBitmap() error {
	info := bitmapInfo{}
	info.Header.Size = uint32(unsafe.Sizeof(info.Header))
	info.Header.Width = int32(c.frameW)
	info.Header.Height = -int32(c.frameH) // top-down
	info.Header.Planes = 1
	info.Header.BitCount = biBitCount
	info.Header.Compression = biCompressRL

	var bits unsafe.Pointer
	dib, _, _ := procCreateDIBSection.Call(
		c.screenDC,
		uintptr(unsafe.Pointer(&info)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if dib == 0 || bits == nil {
		return domain.NewError(domain.ErrInternal, "capture: failed to create DIB section")
	}
	old, _, _ := procSelectObject.Call(c.memDC, dib)
	c.dib = dib
	c.oldObj = old
	c.dibBits = bits
	c.bitmapW = c.frameW
	c.bitmapH = c.frameH
	return nil
}

func (c *GdiCapturer) blitToDib() bool {
	if c.dibBits == nil || c.screenDC == 0 || c.memDC == 0 {
		return false
	}
	if c.screenW == c.frameW && c.screenH == c.frameH {
		r, _, _ := procBitBlt.Call(
			c.memDC, 0, 0, uintptr(c.frameW), uintptr(c.frameH),
			c.screenDC, uintptr(c.originX), uintptr(c.originY), srcCopy,
		)
		if r == 0 {
			return false
		}
	} else {
		procSetStretchBltMode.Call(c.memDC, halftone)
		r, _, _ := procStretchBlt.Call(
			c.memDC, 0, 0, uintptr(c.frameW), uintptr(c.frameH),
			c.screenDC, uintptr(c.originX), uintptr(c.originY), uintptr(c.screenW), uintptr(c.screenH),
			srcCopy,
		)
		if r == 0 {
			return false
		}
	}
	_, _, _ = procGdiFlush.Call()
	return true
}

func (c *GdiCapturer) copyDibToBuffer() {
	src := unsafe.Slice((*byte)(c.dibBits), c.frameW*c.frameH*4)
	dst := c.buffers[c.activeBuf]
	n := len(dst)
	if len(src) < n {
		n = len(src)
	}
	copy(dst[:n], src[:n])
}

func (c *GdiCapturer) refreshScreenSize() {
	if x, y, w, h, ok := monitorRect(c.monitor); ok {
		c.originX, c.originY = x, y
		c.screenW, c.screenH = w, h
		return
	}
	c.originX, c.originY = 0, 0
	w := getSystemMetrics(smCxScreen)
	h := getSystemMetrics(smCyScreen)
	if w > 0 {
		c.screenW = w
	}
	if h > 0 {
		c.screenH = h
	}
	if c.screenW == 0 || c.screenH == 0 {
		c.screenW = 1920
		c.screenH = 1080
	}
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

func monitorRect(index int) (int, int, int, int, bool) {
	if index < 0 {
		return 0, 0, 0, 0, false
	}
	var count int
	var mon rect
	cb := syscall.NewCallback(func(hMonitor uintptr, hdc uintptr, lprc uintptr, data uintptr) uintptr {
		if count == index {
			var mi monitorInfo
			mi.Size = uint32(unsafe.Sizeof(mi))
			r, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&mi)))
			if r != 0 {
				mon = mi.Monitor
			}
		}
		count++
		return 1
	})
	procEnumDisplayMonitors.Call(0, 0, cb, 0)
	if count <= index {
		return 0, 0, 0, 0, false
	}
	w := int(mon.Right - mon.Left)
	h := int(mon.Bottom - mon.Top)
	if w <= 0 || h <= 0 {
		return 0, 0, 0, 0, false
	}
	return int(mon.Left), int(mon.Top), w, h, true
}

func (c *GdiCapturer) targetSize() (int, int) {
	if c.screenW == 0 || c.screenH == 0 {
		c.refreshScreenSize()
	}
	return computeTargetSize(c.screenW, c.screenH, c.maxWidth)
}

func (c *GdiCapturer) releaseBitmap() {
	if c.dib != 0 {
		if c.oldObj != 0 {
			procSelectObject.Call(c.memDC, c.oldObj)
			c.oldObj = 0
		}
		procDeleteObject.Call(c.dib)
		c.dib = 0
		c.dibBits = nil
	}
}

func (c *GdiCapturer) releaseGdi() {
	c.releaseBitmap()
	if c.memDC != 0 {
		procDeleteDC.Call(c.memDC)
		c.memDC = 0
	}
	if c.screenDC != 0 {
		procReleaseDC.Call(0, c.screenDC)
		c.screenDC = 0
	}
}

func getSystemMetrics(index int) int {
	r, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(r)
}

var _ [40]byte = [unsafe.Sizeof(bitmapInfoHeader{})]byte{}

var _ port.ScreenCapturerPort = (*GdiCapturer)(nil)
