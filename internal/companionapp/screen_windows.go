//go:build windows

package companionapp

import (
	"fmt"
	"image"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

// Windows screen capture via GDI, standing in for Electron's
// desktopCapturer (0.8.x). The process declares per-monitor-v2 DPI
// awareness so monitor geometry arrives in real physical pixels;
// screen.list then reports DIP sizes (physical ÷ scaleFactor),
// matching Electron's Display.size semantics.
//
// Enumeration order: EnumDisplayMonitors order, stable-sorted so
// the primary display is index 0 — the position callers observed
// under 0.8.x (display 0 was the primary). Whether the OS order of
// the remaining monitors matches desktopCapturer's exactly cannot
// be verified from the build VM; flagged in BUILD_NOTES.

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	shcore = syscall.NewLazyDLL("shcore.dll")

	procEnumDisplayMonitors           = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procGetDC                         = user32.NewProc("GetDC")
	procReleaseDC                     = user32.NewProc("ReleaseDC")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procCreateCompatibleDC            = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap        = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject                  = gdi32.NewProc("SelectObject")
	procBitBlt                        = gdi32.NewProc("BitBlt")
	procDeleteDC                      = gdi32.NewProc("DeleteDC")
	procDeleteObject                  = gdi32.NewProc("DeleteObject")
	procGetDIBits                     = gdi32.NewProc("GetDIBits")
	procSetProcessDpiAwareness        = shcore.NewProc("SetProcessDpiAwareness")
	procGetDpiForMonitor              = shcore.NewProc("GetDpiForMonitor")
)

const (
	monitorinfofPrimary = 0x00000001
	srccopy             = 0x00CC0020
	captureblt          = 0x40000000
	dibRGBColors        = 0
)

// dpiAwarenessContextPerMonitorAwareV2 is (HANDLE)-4.
var dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)

type winRect struct{ Left, Top, Right, Bottom int32 }

type monitorInfoEx struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
	Device  [32]uint16
}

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

type winDisplay struct {
	raw   RawDisplay
	left  int32
	top   int32
	physW int
	physH int
}

var dpiOnce sync.Once

// ensureDPIAwareness declares per-monitor DPI awareness (best
// effort, newest API first). Without it Windows virtualizes the
// geometry of a DPI-unaware process and every number lies.
func ensureDPIAwareness() {
	dpiOnce.Do(func() {
		if err := procSetProcessDpiAwarenessContext.Find(); err == nil {
			ret, _, _ := procSetProcessDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorAwareV2)
			if ret != 0 {
				return
			}
		}
		if err := procSetProcessDpiAwareness.Find(); err == nil {
			// PROCESS_PER_MONITOR_DPI_AWARE = 2.
			ret, _, _ := procSetProcessDpiAwareness.Call(2)
			if ret == 0 { // S_OK
				return
			}
		}
		procSetProcessDPIAware.Call()
	})
}

// enumSink collects the enumeration in progress. EnumDisplayMonitors
// invokes its callback synchronously on the calling goroutine, so a
// package-level sink is safe (enumerations are serialized by the
// dispatcher's one-call-at-a-time pipe) — and it keeps the display
// list out of a uintptr round-trip.
var enumSink *[]winDisplay

var enumMonitorsCallback = syscall.NewCallback(func(hMonitor, _hdc, _lprcClip, _lParam uintptr) uintptr {
	list := enumSink
	info := monitorInfoEx{Size: uint32(unsafe.Sizeof(monitorInfoEx{}))}
	ret, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		return 1 // skip the un-describable, keep enumerating
	}
	physW := int(info.Monitor.Right - info.Monitor.Left)
	physH := int(info.Monitor.Bottom - info.Monitor.Top)
	scale := 1.0
	var dpiX, dpiY uint32
	if err := procGetDpiForMonitor.Find(); err == nil {
		// MDT_EFFECTIVE_DPI = 0.
		hr, _, _ := procGetDpiForMonitor.Call(hMonitor, 0, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
		if hr == 0 && dpiX > 0 {
			scale = float64(dpiX) / 96.0
		}
	}
	*list = append(*list, winDisplay{
		raw: RawDisplay{
			Width:       math.Round(float64(physW) / scale),
			Height:      math.Round(float64(physH) / scale),
			ScaleFactor: scale,
			IsPrimary:   info.Flags&monitorinfofPrimary != 0,
		},
		left:  info.Monitor.Left,
		top:   info.Monitor.Top,
		physW: physW,
		physH: physH,
	})
	return 1
})

func enumerateDisplays() ([]winDisplay, error) {
	ensureDPIAwareness()
	var list []winDisplay
	enumSink = &list
	defer func() { enumSink = nil }()
	ret, _, callErr := procEnumDisplayMonitors.Call(0, 0, enumMonitorsCallback, 0)
	if ret == 0 {
		return nil, fmt.Errorf("EnumDisplayMonitors failed: %v", callErr)
	}
	// Primary first, the rest in OS enumeration order (stable).
	for i, d := range list {
		if d.raw.IsPrimary && i != 0 {
			copy(list[1:i+1], list[0:i])
			list[0] = d
			break
		}
	}
	return list, nil
}

// WindowsScreen is the GDI ScreenProvider.
type WindowsScreen struct{}

func (WindowsScreen) Displays() ([]RawDisplay, error) {
	list, err := enumerateDisplays()
	if err != nil {
		return nil, err
	}
	out := make([]RawDisplay, len(list))
	for i, d := range list {
		out[i] = d.raw
	}
	return out, nil
}

func (WindowsScreen) CaptureNative(index int) (image.Image, error) {
	list, err := enumerateDisplays()
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(list) {
		return nil, fmt.Errorf("display index %d out of range", index)
	}
	d := list[index]
	if d.physW <= 0 || d.physH <= 0 {
		return nil, fmt.Errorf("display %d has no size", index)
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC failed")
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)

	bitmap, _, _ := procCreateCompatibleBitmap.Call(screenDC, uintptr(d.physW), uintptr(d.physH))
	if bitmap == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(bitmap)

	old, _, _ := procSelectObject.Call(memDC, bitmap)
	if old == 0 {
		return nil, fmt.Errorf("SelectObject failed")
	}
	defer procSelectObject.Call(memDC, old)

	ok, _, _ := procBitBlt.Call(memDC, 0, 0, uintptr(d.physW), uintptr(d.physH),
		screenDC, uintptr(int(d.left)), uintptr(int(d.top)), srccopy|captureblt)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt failed")
	}

	// Pull the pixels out top-down as 32bpp BGRA.
	pixels := make([]byte, d.physW*d.physH*4)
	bmi := bitmapInfoHeader{
		Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:    int32(d.physW),
		Height:   -int32(d.physH), // negative = top-down
		Planes:   1,
		BitCount: 32,
	}
	lines, _, _ := procGetDIBits.Call(memDC, bitmap, 0, uintptr(d.physH),
		uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&bmi)), dibRGBColors)
	if lines == 0 {
		return nil, fmt.Errorf("GetDIBits failed")
	}

	img := image.NewRGBA(image.Rect(0, 0, d.physW, d.physH))
	for i := 0; i < d.physW*d.physH; i++ {
		b, g, r := pixels[i*4+0], pixels[i*4+1], pixels[i*4+2]
		img.Pix[i*4+0] = r
		img.Pix[i*4+1] = g
		img.Pix[i*4+2] = b
		img.Pix[i*4+3] = 0xFF
	}
	return img, nil
}

// DefaultScreenProvider returns the platform's screen provider.
func DefaultScreenProvider() ScreenProvider { return WindowsScreen{} }
