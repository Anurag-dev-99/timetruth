//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetLastInputInfo         = user32.NewProc("GetLastInputInfo")
	procOpenProcess              = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageW   = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle              = kernel32.NewProc("CloseHandle")
	procGetTickCount             = kernel32.NewProc("GetTickCount")
)

const processQueryLimitedInformation = 0x1000

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

// ForegroundSample captures the active Windows foreground window and idle time.
type ForegroundSample struct {
	ProcessPath string
	WindowTitle string
	IdleMS      uint64
}

// SampleForegroundWindow inspects the active Windows foreground application via Win32 APIs.
func SampleForegroundWindow() (ForegroundSample, error) {
	var out ForegroundSample
	out.IdleMS = getSystemIdleMS()

	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return out, nil
	}

	titleBuf := make([]uint16, 512)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
	if n > 0 {
		out.WindowTitle = syscall.UTF16ToString(titleBuf[:n])
	}

	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 {
		hProc, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
		if hProc != 0 {
			defer procCloseHandle.Call(hProc)
			pathBuf := make([]uint16, 1024)
			size := uint32(len(pathBuf))
			ok, _, _ := procQueryFullProcessImageW.Call(
				hProc,
				0,
				uintptr(unsafe.Pointer(&pathBuf[0])),
				uintptr(unsafe.Pointer(&size)),
			)
			if ok != 0 && size > 0 {
				out.ProcessPath = syscall.UTF16ToString(pathBuf[:size])
			}
		}
	}

	return out, nil
}

func getSystemIdleMS() uint64 {
	var lii lastInputInfo
	lii.cbSize = uint32(unsafe.Sizeof(lii))
	ok, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if ok == 0 {
		return 0
	}
	tick, _, _ := procGetTickCount.Call()
	// Unsigned 32-bit subtraction safely handles the 49.7-day wraparound.
	return uint64(uint32(tick) - lii.dwTime)
}

func openBrowserURL(targetURL string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL).Start()
}
