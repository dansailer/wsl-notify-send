//go:build windows

package main

import (
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Win32 functions used for the Windows Terminal integration. user32.dll and
// kernel32.dll are KnownDLLs, so Windows always loads them from System32.
var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID   = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextLengthW       = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW             = user32.NewProc("GetWindowTextW")
	procGetClassNameW              = user32.NewProc("GetClassNameW")
	procFindWindowW                = user32.NewProc("FindWindowW")
	procEnumWindows                = user32.NewProc("EnumWindows")
	procIsWindow                   = user32.NewProc("IsWindow")
	procIsIconic                   = user32.NewProc("IsIconic")
	procShowWindow                 = user32.NewProc("ShowWindow")
	procSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	procSwitchToThisWindow         = user32.NewProc("SwitchToThisWindow")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

const (
	processQueryLimitedInformation = 0x1000
	swRestore                      = 9
)

// win32Ready reports whether every Win32 function above is available, so the
// integration fails open instead of panicking in LazyProc.Call.
var win32Ready = sync.OnceValue(func() bool {
	return findProcs(procGetForegroundWindow, procGetWindowThreadProcessID, procGetWindowTextLengthW, procGetWindowTextW,
		procGetClassNameW, procFindWindowW, procEnumWindows, procIsWindow, procIsIconic, procShowWindow,
		procSetForegroundWindow, procSwitchToThisWindow, procQueryFullProcessImageNameW) == nil
})

// call runs a Win32 function that takes no pointers and returns its result,
// or 0 when the functions are unavailable. Calls with pointer arguments use
// LazyProc.Call directly after win32Ready, so the compiler keeps the
// pointed-to values in place during the call.
func call(proc *syscall.LazyProc, args ...uintptr) uintptr {
	if !win32Ready() {
		return 0
	}
	r, _, _ := proc.Call(args...)
	return r
}

// foregroundWindowInfo reports the focused window's process and title.
func foregroundWindowInfo() (foregroundWindow, bool) {
	hwnd := call(procGetForegroundWindow)
	if hwnd == 0 {
		return foregroundWindow{}, false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid))) //nolint:gosec // Win32 out parameter
	if pid == 0 {
		return foregroundWindow{}, false
	}
	return foregroundWindow{Process: processImage(pid), Title: windowText(hwnd)}, true
}

func processImage(pid uint32) string {
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer func() { _ = syscall.CloseHandle(handle) }()
	const bufLen = 1024
	buf := make([]uint16, bufLen)
	size := uint32(bufLen)
	if ok, _, _ := procQueryFullProcessImageNameW.Call(uintptr(handle), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 { //nolint:gosec // Win32 buffer and size
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

func windowText(hwnd uintptr) string {
	length := call(procGetWindowTextLengthW, hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) //nolint:gosec // Win32 buffer
	return syscall.UTF16ToString(buf[:n])
}

// isTerminalWindow reports whether hwnd is a Windows Terminal window: the
// Windows Terminal window class, owned by WindowsTerminal.exe (the same
// process check as --skip-if-focused).
func isTerminalWindow(hwnd uintptr) bool {
	if hwnd == 0 || call(procIsWindow, hwnd) == 0 {
		return false
	}
	buf := make([]uint16, 256)
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) //nolint:gosec // Win32 buffer
	if syscall.UTF16ToString(buf[:n]) != terminalWindowClass {
		return false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid))) //nolint:gosec // Win32 out parameter
	return pid != 0 && strings.EqualFold(baseName(processImage(pid)), terminalProcess)
}

// findTerminalWindow returns the first Windows Terminal window in Z order,
// or 0. FindWindow searches top-level windows from the top of the Z order,
// so this is usually, but not guaranteed to be, the most recently active one.
func findTerminalWindow() uintptr {
	class, err := syscall.UTF16PtrFromString(terminalWindowClass)
	if err != nil {
		return 0
	}
	if !win32Ready() {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), 0) //nolint:gosec // Win32 string argument
	if !isTerminalWindow(hwnd) {
		return 0
	}
	return hwnd
}

// activateWindow restores a minimised Windows Terminal window and brings it
// to the foreground. SwitchToThisWindow is the fallback when Windows refuses
// SetForegroundWindow to a process that did not receive the click itself.
func activateWindow(hwnd uintptr) bool {
	if !isTerminalWindow(hwnd) {
		return false
	}
	if call(procIsIconic, hwnd) != 0 {
		call(procShowWindow, hwnd, swRestore)
	}
	if call(procSetForegroundWindow, hwnd) == 0 {
		call(procSwitchToThisWindow, hwnd, 1)
	}
	return true
}

// uiaTimeout bounds the UI Automation search, which waits on Windows
// Terminal and could stall if it hangs; the click then falls back to
// focusing the most recent window.
const uiaTimeout = 5 * time.Second

// selectTerminalTab selects the matching tab and returns its window, or 0.
// The fast path needs only Win32 calls: when the tab is already the selected
// tab of some Windows Terminal window, that window's title matches. Only
// otherwise does it ask UI Automation to select the tab.
func selectTerminalTab(title string) uintptr {
	windows := listTerminalWindows()
	if hwnd := windowWithTitle(windows, title); hwnd != 0 {
		return hwnd
	}
	handles := make([]uintptr, len(windows))
	for i, w := range windows {
		handles[i] = w.HWND
	}
	result := make(chan uintptr, 1)
	go func() { result <- selectTabWithUIA(handles, title) }()
	select {
	case hwnd := <-result:
		if isTerminalWindow(hwnd) {
			return hwnd
		}
	case <-time.After(uiaTimeout):
	}
	return 0
}

// enumWindows state. EnumWindows calls back synchronously on the calling
// thread; the callback is created once because Windows callbacks made with
// syscall.NewCallback are never freed.
var (
	enumMu       sync.Mutex
	enumFound    []uintptr
	enumCallback = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			enumFound = append(enumFound, hwnd)
			return 1 // continue
		})
	})
)

// listTerminalWindows returns the top-level Windows Terminal windows in Z
// order (topmost first) with their titles.
func listTerminalWindows() []terminalWindow {
	if !win32Ready() {
		return nil
	}
	enumMu.Lock()
	enumFound = nil
	_, _, _ = procEnumWindows.Call(enumCallback(), 0)
	found := enumFound
	enumFound = nil
	enumMu.Unlock()

	var windows []terminalWindow
	for _, hwnd := range found {
		if isTerminalWindow(hwnd) {
			windows = append(windows, terminalWindow{HWND: hwnd, Title: windowText(hwnd)})
		}
	}
	return windows
}

var terminalWindows = windowActions{
	selectTab:  selectTerminalTab,
	findWindow: findTerminalWindow,
	activate:   activateWindow,
}
