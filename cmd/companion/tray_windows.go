//go:build windows

package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"musebridge/internal/audit"
	"musebridge/internal/companionapp"
	"musebridge/internal/config"
)

// The tray icon, raw Win32 (Shell_NotifyIcon) rather than a
// systray library: the redesign's rule is few, pinned deps, and
// the surface here is small — one icon, a tooltip that carries
// the service status, and a context menu with the status lines
// plus "open config" / "open audit log" / "quit" (REDESIGN axis
// 5). The status text itself is shaped in internal/companionapp
// (SummarizeStatus) where it is testable.
//
//go:embed icon.ico
var trayIconICO []byte

type trayDeps struct {
	DataDir   string
	Version   string
	Connected func() bool
	OnQuit    func()
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procSetTimer            = user32.NewProc("SetTimer")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy    = 0x0002
	wmTimer      = 0x0113
	wmLButtonUp  = 0x0202
	wmRButtonUp  = 0x0205
	trayCallback = 0x0401 // WM_USER + 1

	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	swShowNormal   = 1
	imageIcon      = 1
	lrLoadFromFile = 0x0010
	lrDefaultSize  = 0x0040
	idiApplication = 32512

	statusRefreshMs = 2000
)

const (
	menuStatus = 1
	menuLast   = 2
	menuCount  = 3
	menuConfig = 4
	menuAudit  = 5
	menuQuit   = 6
)

type point struct{ X, Y int32 }

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassEx struct {
	Size          uint32
	Style         uint32
	LpfnWndProc   uintptr
	ClsExtra      int32
	WndExtra      int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GUIDItem         [16]byte
	HBalloonIcon     uintptr
}

type trayState struct {
	deps    trayDeps
	hwnd    uintptr
	nid     notifyIconData
	lastTip string
}

var gTray *trayState

var trayWndProc = syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case trayCallback:
		if lParam == wmRButtonUp || lParam == wmLButtonUp {
			gTray.showMenu()
		}
		return 0
	case wmTimer:
		gTray.refreshTip()
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
})

func utf16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return nil
	}
	return p
}

func setTip(nid *notifyIconData, tip string) {
	for i := range nid.SzTip {
		nid.SzTip[i] = 0
	}
	u, err := syscall.UTF16FromString(tip)
	if err != nil {
		return
	}
	if len(u) > len(nid.SzTip) {
		u = u[:len(nid.SzTip)]
	}
	copy(nid.SzTip[:], u)
}

func (t *trayState) status() companionapp.TrayStatus {
	snap := companionapp.ReadStatusSnapshot(t.deps.DataDir)
	return companionapp.SummarizeStatus(t.deps.Connected(), snap, t.deps.Version)
}

func (t *trayState) refreshTip() {
	headline := t.status().Headline
	if headline == t.lastTip {
		return
	}
	t.lastTip = headline
	setTip(&t.nid, headline)
	t.nid.UFlags = nifTip
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&t.nid)))
}

func appendItem(menu uintptr, flags uint32, id uintptr, text string) {
	procAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(utf16(text))))
}

func (t *trayState) showMenu() {
	st := t.status()
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	disabled := uintptr(mfString | mfGrayed | mfDisabled)
	appendItem(menu, uint32(disabled), menuStatus, st.Headline)
	appendItem(menu, uint32(disabled), menuLast, st.LastLine)
	appendItem(menu, uint32(disabled), menuCount, st.CountLine)
	appendItem(menu, mfSeparator, 0, "")
	appendItem(menu, mfString, menuConfig, "Open config file")
	appendItem(menu, mfString, menuAudit, "Open audit log")
	appendItem(menu, mfSeparator, 0, "")
	appendItem(menu, mfString, menuQuit, "Quit companion")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd,
		uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	switch cmd {
	case menuConfig:
		openPath(config.FilePath(t.deps.DataDir), t.deps.DataDir)
	case menuAudit:
		openPath(filepath.Join(t.deps.DataDir, audit.AuditFileName), t.deps.DataDir)
	case menuQuit:
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&t.nid)))
		procDestroyWindow.Call(t.hwnd)
	}
}

// openPath opens a file with its default handler; a file that
// does not exist yet (an audit log before the first call) falls
// back to opening its folder.
func openPath(path, fallbackDir string) {
	target := path
	if _, err := os.Stat(target); err != nil {
		target = fallbackDir
	}
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(utf16("open"))),
		uintptr(unsafe.Pointer(utf16(target))), 0, 0, swShowNormal)
}

// loadTrayIcon extracts the embedded .ico once and loads it; any
// failure degrades to the stock application icon rather than no
// tray at all.
func loadTrayIcon() uintptr {
	tmp := filepath.Join(os.TempDir(), "muse-bridge-companion-icon.ico")
	if info, err := os.Stat(tmp); err != nil || info.Size() != int64(len(trayIconICO)) {
		_ = os.WriteFile(tmp, trayIconICO, 0o644)
	}
	if p := utf16(tmp); p != nil {
		icon, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, 0, 0, lrLoadFromFile|lrDefaultSize)
		if icon != 0 {
			return icon
		}
	}
	icon, _, _ := procLoadIconW.Call(0, uintptr(idiApplication))
	return icon
}

func runTray(deps trayDeps) {
	gTray = &trayState{deps: deps}
	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className := utf16("MuseBridgeCompanionTray")
	wc := wndClassEx{
		Size:          uint32(unsafe.Sizeof(wndClassEx{})),
		LpfnWndProc:   trayWndProc,
		HInstance:     hInstance,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf16("Muse Bridge Companion"))),
		0, 0, 0, 0, 0, ^uintptr(2) /* HWND_MESSAGE */, 0, hInstance, 0)
	if hwnd == 0 {
		// No window, no tray: block forever is wrong and exiting
		// would kill the pipe loop with us; the companion's real
		// work is the pipe, so fall back to waiting on quit via
		// the message loop of a null window is not possible —
		// degrade to a plain sleep loop until killed.
		select {}
	}
	gTray.hwnd = hwnd
	icon := loadTrayIcon()
	gTray.nid = notifyIconData{
		CbSize:           uint32(unsafe.Sizeof(notifyIconData{})),
		HWnd:             hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: trayCallback,
		HIcon:            icon,
	}
	setTip(&gTray.nid, gTray.status().Headline)
	gTray.lastTip = gTray.status().Headline
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&gTray.nid)))
	procSetTimer.Call(hwnd, 1, statusRefreshMs, 0)

	var m winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if ret == 0 || ret == ^uintptr(0) { // WM_QUIT or error
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	if deps.OnQuit != nil {
		deps.OnQuit()
	}
}
