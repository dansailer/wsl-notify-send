package main

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Windows Terminal integration. The platform-independent rules live here so
// they can be tested everywhere; focus_windows.go provides the Win32 calls.

const (
	terminalProcess     = "WindowsTerminal.exe"
	terminalWindowClass = "CASCADIA_HOSTING_WINDOW_CLASS"
)

// foregroundWindow describes the window that has keyboard focus.
type foregroundWindow struct {
	Process string // full image path of the owning process
	Title   string // window title; Windows Terminal shows the selected tab's title
}

// suppressedByFocus reports whether a toast is redundant because Windows
// Terminal is the foreground window and, when match is set, its title (the
// selected tab's title) contains match, ignoring case. Any other foreground
// application, including other terminals, never suppresses a toast.
func suppressedByFocus(fg foregroundWindow, match string) bool {
	if !strings.EqualFold(baseName(fg.Process), terminalProcess) {
		return false
	}
	return match == "" || containsFold(fg.Title, match)
}

// containsFold reports whether s contains sub, ignoring case.
func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// terminalWindow is a top-level Windows Terminal window. Its title is the
// title of its selected tab.
type terminalWindow struct {
	HWND  uintptr
	Title string
}

// windowWithTitle returns the first window whose title contains title,
// ignoring case, or 0. A match means the wanted tab is already the selected
// tab of that window, so it only needs to be brought to the front.
func windowWithTitle(windows []terminalWindow, title string) uintptr {
	if title == "" {
		return 0
	}
	for _, w := range windows {
		if containsFold(w.Title, title) {
			return w.HWND
		}
	}
	return 0
}

// chooseTerminalTab finds the window that holds the tab whose title contains
// title. The fast path needs no UI Automation: a window whose title matches
// already shows that tab. Otherwise viaUIA selects the tab; it is given at
// most timeout, after which the caller falls back to the most recent window.
func chooseTerminalTab(windows []terminalWindow, title string, viaUIA func([]uintptr, string) uintptr, timeout time.Duration) uintptr {
	if hwnd := windowWithTitle(windows, title); hwnd != 0 {
		return hwnd
	}
	handles := make([]uintptr, len(windows))
	for i, w := range windows {
		handles[i] = w.HWND
	}
	result := make(chan uintptr, 1)
	go func() { result <- viaUIA(handles, title) }()
	select {
	case hwnd := <-result:
		return hwnd
	case <-time.After(timeout):
		return 0
	}
}

// baseName returns the last element of a Windows or slash-separated path.
func baseName(path string) string {
	if i := strings.LastIndexAny(path, "\\/"); i >= 0 {
		return path[i+1:]
	}
	return path
}

// windowActions are the Win32 operations behind click-to-focus. A zero
// window handle means "not found".
type windowActions struct {
	selectTab  func(title string) uintptr // selects the matching tab, returns its window
	findWindow func() uintptr             // the most recently active Windows Terminal window
	activate   func(hwnd uintptr) bool    // restores and focuses the window
}

// focusTerminal brings Windows Terminal to the front: the window with the
// tab whose title contains title (selecting that tab), otherwise the most
// recent Windows Terminal window. It reports whether a window was activated.
func focusTerminal(title string, w windowActions) bool {
	var hwnd uintptr
	if title != "" {
		hwnd = w.selectTab(title)
	}
	if hwnd == 0 {
		hwnd = w.findWindow()
	}
	return hwnd != 0 && w.activate(hwnd)
}

// handleFocusURI runs when the user clicks a toast created with
// --focus-on-click. An invalid URI is rejected; a missing Windows Terminal is
// not an error, because there is nothing left to do.
func handleFocusURI(args []string, stderr io.Writer, w windowActions, debug bool) int {
	if len(args) != 1 {
		writeLine(stderr, "notify-send: --handle-uri takes exactly one URI")
		return 2
	}
	title, err := parseFocusURI(args[0])
	if err != nil {
		writef(stderr, "notify-send: %v\n", err)
		return 2
	}
	if !focusTerminal(title, w) && debug {
		writeLine(stderr, "notify-send: no Windows Terminal window to focus")
	}
	return 0
}

// suppressedMessage is the debug line for a toast skipped by --skip-if-focused.
func suppressedMessage(fg foregroundWindow) string {
	return fmt.Sprintf("notify-send: toast suppressed, Windows Terminal is in the foreground (title %q)\n", fg.Title)
}
