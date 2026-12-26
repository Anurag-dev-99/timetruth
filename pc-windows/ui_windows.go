//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procShellNotifyIconW     = shell32.NewProc("Shell_NotifyIconW")
	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procRegisterWindowMsgW   = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	procAppendMenuW          = user32.NewProc("AppendMenuW")
	procTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	procDestroyMenu          = user32.NewProc("DestroyMenu")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procShowWindow           = user32.NewProc("ShowWindow")
	procMoveWindow           = user32.NewProc("MoveWindow")
	procInvalidateRect       = user32.NewProc("InvalidateRect")
	procBeginPaint           = user32.NewProc("BeginPaint")
	procEndPaint             = user32.NewProc("EndPaint")
	procDrawTextW            = user32.NewProc("DrawTextW")
	procSetLayeredWindowAttr = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowRgn         = user32.NewProc("SetWindowRgn")
	procSystemParamsInfoW    = user32.NewProc("SystemParametersInfoW")
	procLoadIconW            = user32.NewProc("LoadIconW")
	procLoadCursorW          = user32.NewProc("LoadCursorW")
	procCreateIconIndirect   = user32.NewProc("CreateIconIndirect")
	procDestroyIcon          = user32.NewProc("DestroyIcon")
	procOpenClipboard        = user32.NewProc("OpenClipboard")
	procEmptyClipboard       = user32.NewProc("EmptyClipboard")
	procSetClipboardData     = user32.NewProc("SetClipboardData")
	procCloseClipboard       = user32.NewProc("CloseClipboard")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW     = kernel32.NewProc("CreateMutexW")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlockK32  = kernel32.NewProc("GlobalUnlock")

	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap     = gdi32.NewProc("CreateBitmap")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procCreatePen        = gdi32.NewProc("CreatePen")
	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procCreateRoundRectR = gdi32.NewProc("CreateRoundRectRgn")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procRoundRect        = gdi32.NewProc("RoundRect")
	procEllipse          = gdi32.NewProc("Ellipse")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procSetTextColor     = gdi32.NewProc("SetTextColor")

	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

const (
	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmCommand        = 0x0111
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1
	wmRefreshUI      = wmApp + 2
	wmShowBalloon    = wmApp + 3
	wmQuitApp        = wmApp + 4

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo    = 0x00000001
	niifNoSound = 0x00000010

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton  = 0x0002
	tpmBottomAlign  = 0x0020
	tpmReturnCmd    = 0x0100

	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	swHide           = 0
	swShowNoActivate = 4

	lwaAlpha         = 0x00000002
	spiGetWorkArea   = 0x0030
	dtSingleLine     = 0x00000020
	dtVCenter        = 0x00000004
	dtLeft           = 0x00000000
	dtEndEllipsis    = 0x00008000
	transparentBk    = 1
	psSolid          = 0
	gmemMoveable     = 0x0002
	cfUnicodeText    = 13

	hkeyCurrentUser  = 0x80000001
	keyRead          = 0x20019
	keySetValue      = 0x0002
	regSZ            = 1
	errorAlreadyEx   = 183

	cmdOpenDash   = 1001
	cmdCopyPin    = 1002
	cmdOpenData   = 1003
	cmdTogglePill = 1004
	cmdToggleAlrt = 1005
	cmdTogglePaus = 1006
	cmdToggleAuto = 1007
	cmdExit       = 1008
)

type winPoint struct {
	x int32
	y int32
}

type winRect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

type winMsg struct {
	hWnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winGUID struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         winGUID
	hBalloonIcon     uintptr
}

type paintStruct struct {
	hdc        uintptr
	fErase     int32
	rcPaint    winRect
	fRestore   int32
	fIncUpdate int32
	rgbRes     [32]byte
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

const (
	autoStartRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartValName = "TimeTruth"
)

// AcquireSingleInstance ensures only one TimeTruth.exe runs per user session.
// If another instance is already running, returns (nil, false).
func AcquireSingleInstance() (func(), bool) {
	namePtr, _ := syscall.UTF16PtrFromString(`Local\TimeTruth_SingleInstance_v2`)
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return func() {}, true
	}
	if errno, ok := err.(syscall.Errno); ok && errno == errorAlreadyEx {
		procCloseHandle.Call(h)
		return nil, false
	}
	return func() {
		procCloseHandle.Call(h)
	}, true
}

// IsAutoStartEnabled reports whether TimeTruth is registered in HKCU\...\Run.
func IsAutoStartEnabled() bool {
	subKey, _ := syscall.UTF16PtrFromString(autoStartRegPath)
	valName, _ := syscall.UTF16PtrFromString(autoStartValName)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)
	var typ, size uint32
	r, _, _ = procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(valName)), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	return r == 0 && size > 2
}

// SetAutoStart adds or removes TimeTruth from Windows Startup (current user, no admin needed).
func SetAutoStart(enable bool) error {
	subKey, _ := syscall.UTF16PtrFromString(autoStartRegPath)
	valName, _ := syscall.UTF16PtrFromString(autoStartValName)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return fmt.Errorf("failed to open Run registry key (code %d)", r)
	}
	defer procRegCloseKey.Call(hKey)

	if !enable {
		procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf(`"%s" -no-browser`, exePath)
	utf16Cmd, err := syscall.UTF16FromString(cmd)
	if err != nil {
		return err
	}
	byteLen := uint32(len(utf16Cmd) * 2)
	r, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&utf16Cmd[0])),
		uintptr(byteLen),
	)
	if r != 0 {
		return fmt.Errorf("failed to set Run registry value (code %d)", r)
	}
	return nil
}

func openFolderInExplorer(dir string) {
	_ = exec.Command("explorer.exe", dir).Start()
}

func copyTextToClipboard(hwnd uintptr, text string) bool {
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return false
	}
	byteLen := uintptr(len(utf16) * 2)
	ok, _, _ := procOpenClipboard.Call(hwnd)
	if ok == 0 {
		return false
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(utf16))
	copy(dst, utf16)
	procGlobalUnlockK32.Call(hMem)
	res, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem)
	return res != 0
}

// trayUIController holds the Win32 Tray + Auto-Hiding Floating Pill state on a single UI thread.
type trayUIController struct {
	cfg     *ConfigManager
	coord   *TrackerCoordinator
	dataDir string
	onExit  func()

	trayHwnd         uintptr
	pillHwnd         uintptr
	iconNormal       uintptr
	iconBurn         uintptr
	iconPaused       uintptr
	currentIcon      uintptr
	pillFont         uintptr
	wmTaskbarCreated uint32

	mu           sync.Mutex
	pillVisible  bool
	pillText     string
	pillOverBudg bool
	balloonTitle string
	balloonBody  string
	lastTip      string
}

var (
	activeTrayCtrl *trayUIController
	trayMu         sync.Mutex
)

// RunDesktopUI starts the native Windows System Tray icon, right-click menu, balloon notifications,
// and auto-hiding floating burn pill. Blocks until ctx is canceled or user clicks Exit.
func RunDesktopUI(ctx context.Context, cfg *ConfigManager, coord *TrackerCoordinator, dataDir string, onExit func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ctrl := &trayUIController{
		cfg:     cfg,
		coord:   coord,
		dataDir: dataDir,
		onExit:  onExit,
	}
	trayMu.Lock()
	activeTrayCtrl = ctrl
	trayMu.Unlock()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	tbcStr, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbcMsg, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(tbcStr)))
	ctrl.wmTaskbarCreated = uint32(tbcMsg)

	ctrl.iconNormal = createTrayIconRGBA(255, 77, 90, 245, 158, 11)   // Coral -> Amber
	ctrl.iconBurn = createTrayIconRGBA(255, 42, 66, 255, 92, 56)     // Intense Crimson while burning
	ctrl.iconPaused = createTrayIconRGBA(100, 116, 139, 71, 85, 105) // Muted slate while paused
	ctrl.currentIcon = ctrl.iconNormal

	defer func() {
		if ctrl.trayHwnd != 0 {
			ctrl.removeTrayIcon()
			procDestroyWindow.Call(ctrl.trayHwnd)
		}
		if ctrl.pillHwnd != 0 {
			procDestroyWindow.Call(ctrl.pillHwnd)
		}
		if ctrl.pillFont != 0 {
			procDeleteObject.Call(ctrl.pillFont)
		}
		for _, ic := range []uintptr{ctrl.iconNormal, ctrl.iconBurn, ctrl.iconPaused} {
			if ic != 0 {
				procDestroyIcon.Call(ic)
			}
		}
	}()

	// Register hidden tray message window
	trayClass, _ := syscall.UTF16PtrFromString("TimeTruthTrayHostWnd")
	trayWC := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: trayClass,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&trayWC)))

	trayTitle, _ := syscall.UTF16PtrFromString("TimeTruth")
	ctrl.trayHwnd, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(trayClass)),
		uintptr(unsafe.Pointer(trayTitle)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)

	// Register floating burn pill window (always-on-top, non-activating, no taskbar icon)
	pillClass, _ := syscall.UTF16PtrFromString("TimeTruthBurnPillWnd")
	hCursor, _, _ := procLoadCursorW.Call(0, 32649) // IDC_HAND
	pillWC := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(pillWndProc),
		hInstance:     hInst,
		hCursor:       hCursor,
		lpszClassName: pillClass,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&pillWC)))

	ctrl.pillFont = createPillFont()
	pillTitle, _ := syscall.UTF16PtrFromString("TimeTruth Pill")
	ctrl.pillHwnd, _, _ = procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow|wsExLayered|wsExNoActivate,
		uintptr(unsafe.Pointer(pillClass)),
		uintptr(unsafe.Pointer(pillTitle)),
		wsPopup,
		0, 0, 310, 34,
		0, 0, hInst, 0,
	)
	if ctrl.pillHwnd != 0 {
		procSetLayeredWindowAttr.Call(ctrl.pillHwnd, 0, 238, lwaAlpha)
		ctrl.positionPillWindow(310, 34)
	}

	ctrl.addTrayIcon()

	// Hook coordinator events so tray tooltip & floating pill update live
	coord.SetHooks(
		func() {
			if ctrl.trayHwnd != 0 {
				procPostMessageW.Call(ctrl.trayHwnd, wmRefreshUI, 0, 0)
			}
		},
		func(title, body string) {
			ctrl.mu.Lock()
			ctrl.balloonTitle = title
			ctrl.balloonBody = body
			ctrl.mu.Unlock()
			if ctrl.trayHwnd != 0 {
				procPostMessageW.Call(ctrl.trayHwnd, wmShowBalloon, 0, 0)
			}
		},
	)

	// Periodic safety refresh (every 5s) + context cancellation watcher
	go func() {
		tk := time.NewTicker(5 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				if ctrl.trayHwnd != 0 {
					procPostMessageW.Call(ctrl.trayHwnd, wmQuitApp, 0, 0)
				}
				return
			case <-tk.C:
				if ctrl.trayHwnd != 0 {
					procPostMessageW.Call(ctrl.trayHwnd, wmRefreshUI, 0, 0)
				}
			}
		}
	}()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	ctrl := activeTrayCtrl
	if ctrl != nil && ctrl.wmTaskbarCreated != 0 && msg == ctrl.wmTaskbarCreated {
		ctrl.addTrayIcon()
		return 0
	}

	switch msg {
	case wmTrayCallback:
		ev := uint32(lParam & 0xFFFF)
		if ev == wmLButtonUp || ev == wmLButtonDblClk {
			if ctrl != nil {
				c := ctrl.cfg.Get()
				openBrowserURL(fmt.Sprintf("http://127.0.0.1:%d", c.Port))
			}
		} else if ev == wmRButtonUp {
			if ctrl != nil {
				ctrl.showContextMenu()
			}
		}
		return 0

	case wmRefreshUI:
		if ctrl != nil {
			ctrl.refreshTrayAndPill()
		}
		return 0

	case wmShowBalloon:
		if ctrl != nil {
			ctrl.mu.Lock()
			t, b := ctrl.balloonTitle, ctrl.balloonBody
			ctrl.mu.Unlock()
			if t != "" {
				ctrl.showTrayBalloon(t, b)
			}
		}
		return 0

	case wmQuitApp:
		procPostQuitMessage.Call(0)
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func pillWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	ctrl := activeTrayCtrl
	switch msg {
	case wmPaint:
		if ctrl != nil {
			ctrl.paintPill(hwnd)
			return 0
		}
	case wmLButtonUp:
		if ctrl != nil {
			c := ctrl.cfg.Get()
			openBrowserURL(fmt.Sprintf("http://127.0.0.1:%d", c.Port))
		}
		return 0
	case wmRButtonUp:
		if ctrl != nil {
			ctrl.showPillMenu()
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (c *trayUIController) addTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = c.trayHwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = c.currentIcon
	setUTF16Fixed(nid.szTip[:], "TimeTruth — Real-Time PC + Mobile Tracker")
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (c *trayUIController) removeTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = c.trayHwnd
	nid.uID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (c *trayUIController) showTrayBalloon(title, body string) {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = c.trayHwnd
	nid.uID = 1
	nid.uFlags = nifInfo
	nid.dwInfoFlags = niifInfo | niifNoSound
	setUTF16Fixed(nid.szInfoTitle[:], title)
	setUTF16Fixed(nid.szInfo[:], body)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (c *trayUIController) refreshTrayAndPill() {
	live := c.coord.GetLiveStatus()
	cfg := c.cfg.Get()

	// 1. Update Tray Icon & Tooltip
	desiredIcon := c.iconNormal
	if live.Paused {
		desiredIcon = c.iconPaused
	} else if live.PC.Active && live.PC.Category == CategoryBurn {
		desiredIcon = c.iconBurn
	}

	tip := fmt.Sprintf("TimeTruth · %s: %s (PC %s · Mobile %s)",
		cfg.BurnLabel,
		formatDurationShort(live.TodayTotalBurnSec),
		formatDurationShort(live.TodayPCBurnSec),
		formatDurationShort(live.TodayMobileBurnSec),
	)
	if live.Paused {
		tip = "TimeTruth · PC Tracking Paused"
	}

	if tip != c.lastTip || desiredIcon != c.currentIcon {
		c.lastTip = tip
		c.currentIcon = desiredIcon
		var nid notifyIconDataW
		nid.cbSize = uint32(unsafe.Sizeof(nid))
		nid.hWnd = c.trayHwnd
		nid.uID = 1
		nid.uFlags = nifIcon | nifTip
		nid.hIcon = desiredIcon
		setUTF16Fixed(nid.szTip[:], tip)
		procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	}

	// 2. Update Auto-Hiding Floating Burn Pill
	if c.pillHwnd == 0 {
		return
	}
	shouldShow := cfg.FloatingPill && !live.Paused && live.PC.Active && live.PC.Category == CategoryBurn
	if !shouldShow {
		if c.pillVisible {
			c.pillVisible = false
			procShowWindow.Call(c.pillHwnd, swHide)
		}
		return
	}

	shortLabel := strings.TrimSpace(strings.Split(live.PC.Label, " (")[0])
	if shortLabel == "" {
		shortLabel = "Burn"
	}
	var detailPart string
	if live.PC.Target == "youtube_shorts" && live.PC.SessionShorts > 0 {
		detailPart = fmt.Sprintf(" (%d shorts)", live.PC.SessionShorts)
	} else if live.PC.Target == "reddit" && live.PC.SubDetail != "" && live.PC.SubDetail != "Home Feed" {
		detailPart = " · " + live.PC.SubDetail
	}

	budgetPart := fmt.Sprintf("Today: %s", formatDurationShort(live.TodayTotalBurnSec))
	if cfg.DailyBudgetMin > 0 {
		budgetPart = fmt.Sprintf("Today: %s / %dm", formatDurationShort(live.TodayTotalBurnSec), cfg.DailyBudgetMin)
	}
	pillTxt := fmt.Sprintf("%s · %s%s  |  %s", shortLabel, formatDurationShort(live.PC.SessionSecs), detailPart, budgetPart)
	overBudget := cfg.DailyBudgetMin > 0 && live.TodayTotalBurnSec >= int64(cfg.DailyBudgetMin)*60

	c.mu.Lock()
	changed := pillTxt != c.pillText || overBudget != c.pillOverBudg
	c.pillText = pillTxt
	c.pillOverBudg = overBudget
	c.mu.Unlock()

	desiredW := int32(len([]rune(pillTxt))*7 + 44)
	if desiredW < 230 {
		desiredW = 230
	}
	if desiredW > 420 {
		desiredW = 420
	}
	if !c.pillVisible || changed {
		c.positionPillWindow(desiredW, 34)
	}
	if !c.pillVisible {
		c.pillVisible = true
		procShowWindow.Call(c.pillHwnd, swShowNoActivate)
	}
	if changed {
		procInvalidateRect.Call(c.pillHwnd, 0, 1)
	}
}

func (c *trayUIController) positionPillWindow(w, h int32) {
	var wa winRect
	procSystemParamsInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
	x := wa.right - w - 18
	y := wa.top + 54
	if x < 0 {
		x = 12
	}
	procMoveWindow.Call(c.pillHwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
	rgn, _, _ := procCreateRoundRectR.Call(0, 0, uintptr(w+1), uintptr(h+1), 18, 18)
	if rgn != 0 {
		procSetWindowRgn.Call(c.pillHwnd, rgn, 1)
	}
}

func (c *trayUIController) paintPill(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	c.mu.Lock()
	txt := c.pillText
	over := c.pillOverBudg
	c.mu.Unlock()

	w := ps.rcPaint.right
	h := ps.rcPaint.bottom
	if w <= 0 {
		w = 310
	}
	if h <= 0 {
		h = 34
	}

	// Dark background + crimson border (brighter when over daily budget)
	bgColor := rgb(16, 20, 29)
	borderColor := rgb(255, 77, 90)
	if over {
		bgColor = rgb(44, 15, 22)
		borderColor = rgb(255, 58, 74)
	}

	bgBrush, _, _ := procCreateSolidBrush.Call(bgColor)
	pen, _, _ := procCreatePen.Call(psSolid, 2, borderColor)
	oldBrush, _, _ := procSelectObject.Call(hdc, bgBrush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	procRoundRect.Call(hdc, 1, 1, uintptr(w-1), uintptr(h-1), 16, 16)
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(bgBrush)
	procDeleteObject.Call(pen)

	// Live crimson indicator dot
	dotBrush, _, _ := procCreateSolidBrush.Call(rgb(255, 77, 90))
	dotPen, _, _ := procCreatePen.Call(psSolid, 1, rgb(255, 77, 90))
	ob2, _, _ := procSelectObject.Call(hdc, dotBrush)
	op2, _, _ := procSelectObject.Call(hdc, dotPen)
	procEllipse.Call(hdc, 12, uintptr(h/2-5), 22, uintptr(h/2+5))
	procSelectObject.Call(hdc, ob2)
	procSelectObject.Call(hdc, op2)
	procDeleteObject.Call(dotBrush)
	procDeleteObject.Call(dotPen)

	// Crisp Segoe UI text
	oldFont, _, _ := procSelectObject.Call(hdc, c.pillFont)
	procSetBkMode.Call(hdc, transparentBk)
	procSetTextColor.Call(hdc, rgb(241, 245, 249))
	rc := winRect{left: 28, top: 0, right: w - 12, bottom: h}
	utf16, _ := syscall.UTF16FromString(txt)
	if len(utf16) > 1 {
		procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&utf16[0])), uintptr(len(utf16)-1), uintptr(unsafe.Pointer(&rc)), dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	}
	procSelectObject.Call(hdc, oldFont)
}

func (c *trayUIController) showContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	cfg := c.cfg.Get()
	live := c.coord.GetLiveStatus()
	ips := ListLANIPs()
	ipStr := "127.0.0.1"
	if len(ips) > 0 {
		ipStr = ips[0]
	}

	header := fmt.Sprintf("TimeTruth • %s:%d • PIN %s", ipStr, cfg.Port, cfg.Pin)
	summary := fmt.Sprintf("%s Today: %s (PC %s • Mobile %s)",
		cfg.BurnLabel,
		formatDurationShort(live.TodayTotalBurnSec),
		formatDurationShort(live.TodayPCBurnSec),
		formatDurationShort(live.TodayMobileBurnSec),
	)

	appendMenuItem(hMenu, mfString|mfGrayed|mfDisabled, 0, header)
	appendMenuItem(hMenu, mfString|mfGrayed|mfDisabled, 0, summary)
	appendMenuItem(hMenu, mfSeparator, 0, "")

	appendMenuItem(hMenu, mfString, cmdOpenDash, "Open Live Dashboard in Browser")
	appendMenuItem(hMenu, mfString, cmdCopyPin, fmt.Sprintf("Copy Pairing PIN (%s)", cfg.Pin))
	appendMenuItem(hMenu, mfString, cmdOpenData, "Open Data Folder")
	appendMenuItem(hMenu, mfSeparator, 0, "")

	pillFlags := uintptr(mfString)
	if cfg.FloatingPill {
		pillFlags |= mfChecked
	}
	appendMenuItem(hMenu, pillFlags, cmdTogglePill, "Show Floating Pill on Burn Sites")

	alertFlags := uintptr(mfString)
	if cfg.MilestoneAlerts {
		alertFlags |= mfChecked
	}
	appendMenuItem(hMenu, alertFlags, cmdToggleAlrt, "Budget Milestone Alerts")

	pauseLabel := "Pause PC Tracking"
	if live.Paused {
		pauseLabel = "Resume PC Tracking"
	}
	appendMenuItem(hMenu, mfString, cmdTogglePaus, pauseLabel)

	autoFlags := uintptr(mfString)
	if IsAutoStartEnabled() {
		autoFlags |= mfChecked
	}
	appendMenuItem(hMenu, autoFlags, cmdToggleAuto, "Start Automatically with Windows")
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, cmdExit, "Exit TimeTruth")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(c.trayHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmBottomAlign|tpmReturnCmd, uintptr(pt.x), uintptr(pt.y), 0, c.trayHwnd, 0)
	c.handleMenuCommand(uint32(cmd))
}

func (c *trayUIController) showPillMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendMenuItem(hMenu, mfString, cmdOpenDash, "Open Full Dashboard")
	appendMenuItem(hMenu, mfString, cmdTogglePill, "Hide Floating Pill")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(c.pillHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmReturnCmd, uintptr(pt.x), uintptr(pt.y), 0, c.pillHwnd, 0)
	c.handleMenuCommand(uint32(cmd))
}

func (c *trayUIController) handleMenuCommand(cmd uint32) {
	switch cmd {
	case cmdOpenDash:
		cfg := c.cfg.Get()
		openBrowserURL(fmt.Sprintf("http://127.0.0.1:%d", cfg.Port))
	case cmdCopyPin:
		cfg := c.cfg.Get()
		if copyTextToClipboard(c.trayHwnd, cfg.Pin) {
			c.showTrayBalloon("Pairing PIN Copied", fmt.Sprintf("PIN %s copied to clipboard.", cfg.Pin))
		}
	case cmdOpenData:
		openFolderInExplorer(c.dataDir)
	case cmdTogglePill:
		cfg := c.cfg.Get()
		_ = c.cfg.SetFloatingPill(!cfg.FloatingPill)
		c.coord.Notify()
	case cmdToggleAlrt:
		cfg := c.cfg.Get()
		_ = c.cfg.SetMilestoneAlerts(!cfg.MilestoneAlerts)
		c.coord.Notify()
	case cmdTogglePaus:
		c.coord.SetPaused(!c.coord.IsPaused())
	case cmdToggleAuto:
		enabled := IsAutoStartEnabled()
		if err := SetAutoStart(!enabled); err == nil {
			stateText := "enabled"
			if enabled {
				stateText = "disabled"
			}
			c.showTrayBalloon("Start with Windows", "Automatic startup "+stateText+".")
		}
	case cmdExit:
		if c.onExit != nil {
			c.onExit()
		}
		procPostQuitMessage.Call(0)
	}
}

func appendMenuItem(hMenu, flags, id uintptr, label string) {
	if label == "" {
		procAppendMenuW.Call(hMenu, flags, id, 0)
		return
	}
	ptr, _ := syscall.UTF16PtrFromString(label)
	procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(ptr)))
}

func setUTF16Fixed(dst []uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(u16) > len(dst) {
		copy(dst[:len(dst)-1], u16[:len(dst)-1])
		dst[len(dst)-1] = 0
		return
	}
	copy(dst, u16)
}

func rgb(r, g, b uint32) uintptr {
	return uintptr(r | (g << 8) | (b << 16))
}

func createPillFont() uintptr {
	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	height := int32(-14)
	h, _, _ := procCreateFontW.Call(
		uintptr(height), // height
		0, 0, 0,
		600, // FW_SEMIBOLD
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(face)),
	)
	return h
}

// createTrayIconRGBA programmatically renders a crisp 32x32 rounded badge icon with "TT" in memory.
func createTrayIconRGBA(r1, g1, b1, r2, g2, b2 int) uintptr {
	const size = 32
	bmi := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       size,
		biHeight:      -size, // top-down
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0, // BI_RGB
	}
	var bits unsafe.Pointer
	hColor, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hColor == 0 || bits == nil {
		fallback, _, _ := procLoadIconW.Call(0, 32512) // IDI_APPLICATION
		return fallback
	}

	pixels := unsafe.Slice((*byte)(bits), size*size*4)
	for y := 0; y < size; y++ {
		ny := (float64(y) + 0.5) / float64(size)
		for x := 0; x < size; x++ {
			nx := (float64(x) + 0.5) / float64(size)
			idx := (y*size + x) * 4

			// Rounded square mask
			rx := absF(nx-0.5) * 2
			ry := absF(ny-0.5) * 2
			const rad = 0.36
			dx := maxF(0, rx-(1-rad))
			dy := maxF(0, ry-(1-rad))
			if dx*dx+dy*dy > rad*rad {
				continue // fully transparent BGRA(0,0,0,0)
			}

			inTop := ny >= 0.22 && ny <= 0.36 && nx >= 0.17 && nx <= 0.83
			inStemL := ny >= 0.36 && ny <= 0.78 && nx >= 0.28 && nx <= 0.43
			inStemR := ny >= 0.36 && ny <= 0.78 && nx >= 0.57 && nx <= 0.72

			if inTop || inStemL || inStemR {
				pixels[idx+0] = 20 // B
				pixels[idx+1] = 14 // G
				pixels[idx+2] = 11 // R
				pixels[idx+3] = 255
			} else {
				t := (nx + ny) * 0.5
				r := byte(float64(r1)*(1-t) + float64(r2)*t)
				g := byte(float64(g1)*(1-t) + float64(g2)*t)
				b := byte(float64(b1)*(1-t) + float64(b2)*t)
				pixels[idx+0] = b
				pixels[idx+1] = g
				pixels[idx+2] = r
				pixels[idx+3] = 255
			}
		}
	}

	hMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, 0)
	ii := iconInfo{
		fIcon:    1,
		hbmMask:  hMask,
		hbmColor: hColor,
	}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	procDeleteObject.Call(hColor)
	if hMask != 0 {
		procDeleteObject.Call(hMask)
	}
	if hIcon == 0 {
		fallback, _, _ := procLoadIconW.Call(0, 32512)
		return fallback
	}
	return hIcon
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
