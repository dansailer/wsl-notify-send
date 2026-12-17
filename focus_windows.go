//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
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

// call runs a Win32 function and returns its result, or 0 when the function
// is unavailable, so the integration fails open instead of panicking.
func call(proc *syscall.LazyProc, args ...uintptr) uintptr {
	if proc.Find() != nil {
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
	call(procGetWindowThreadProcessID, hwnd, uintptr(unsafe.Pointer(&pid))) //nolint:gosec // Win32 out parameter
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
	if call(procQueryFullProcessImageNameW, uintptr(handle), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))) == 0 { //nolint:gosec // Win32 buffer and size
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
	n := call(procGetWindowTextW, hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) //nolint:gosec // Win32 buffer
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
	n := call(procGetClassNameW, hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) //nolint:gosec // Win32 buffer
	if syscall.UTF16ToString(buf[:n]) != terminalWindowClass {
		return false
	}
	var pid uint32
	call(procGetWindowThreadProcessID, hwnd, uintptr(unsafe.Pointer(&pid))) //nolint:gosec // Win32 out parameter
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
	hwnd := call(procFindWindowW, uintptr(unsafe.Pointer(class)), 0) //nolint:gosec // Win32 string argument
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

// selectTabScript selects the first Windows Terminal tab whose title contains
// $env:WSL_NOTIFY_SEND_FOCUS_TITLE (ignoring case) through UI Automation and
// prints the handle of its window. The title is only ever read from the
// environment, never placed in the script text.
const selectTabScript = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
$title = $env:WSL_NOTIFY_SEND_FOCUS_TITLE
if (-not $title) { exit 1 }
$A = [System.Windows.Automation.AutomationElement]
$windows = $A::RootElement.FindAll([System.Windows.Automation.TreeScope]::Children,
  (New-Object System.Windows.Automation.PropertyCondition($A::ClassNameProperty, 'CASCADIA_HOSTING_WINDOW_CLASS')))
$isTab = New-Object System.Windows.Automation.PropertyCondition($A::ControlTypeProperty, [System.Windows.Automation.ControlType]::TabItem)
foreach ($window in $windows) {
  foreach ($tab in $window.FindAll([System.Windows.Automation.TreeScope]::Descendants, $isTab)) {
    if ($tab.Current.Name.IndexOf($title, [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
      $tab.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select()
      [Console]::Out.Write($window.Current.NativeWindowHandle)
      exit 0
    }
  }
}
exit 1
`

const envFocusTitle = "WSL_NOTIFY_SEND_FOCUS_TITLE"

// selectTerminalTab selects the matching tab and returns its window, or 0.
func selectTerminalTab(title string) uintptr {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, powershellPath(), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", selectTabScript) //nolint:gosec // fixed script; the title is passed in the environment
	cmd.Env = withEnv(os.Environ(), map[string]string{envFocusTitle: title})
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	hwnd, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || !isTerminalWindow(uintptr(hwnd)) {
		return 0
	}
	return uintptr(hwnd)
}

var terminalWindows = windowActions{
	selectTab:  selectTerminalTab,
	findWindow: findTerminalWindow,
	activate:   activateWindow,
}
