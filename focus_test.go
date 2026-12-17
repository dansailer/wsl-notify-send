package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSuppressedByFocus(t *testing.T) {
	const wt = `C:\Program Files\WindowsApps\Microsoft.WindowsTerminal_1.23\WindowsTerminal.exe`
	tests := []struct {
		name  string
		fg    foregroundWindow
		match string
		want  bool
	}{
		{"terminal focused, no match", foregroundWindow{wt, "bash"}, "", true},
		{"terminal focused, title matches", foregroundWindow{wt, "opencode · repo [3f5f2596]"}, "3f5f2596", true},
		{"match ignores case", foregroundWindow{wt, "OpenCode [ABCDEF12]"}, "abcdef12", true},
		{"process name ignores case", foregroundWindow{`C:\x\windowsterminal.EXE`, "t"}, "", true},
		{"other tab selected", foregroundWindow{wt, "opencode · repo [deadbeef]"}, "3f5f2596", false},
		{"VS Code focused", foregroundWindow{`C:\Code\Code.exe`, "opencode [3f5f2596]"}, "3f5f2596", false},
		{"classic console focused", foregroundWindow{`C:\Windows\System32\conhost.exe`, "bash"}, "", false},
		{"other terminal focused", foregroundWindow{`C:\WezTerm\wezterm-gui.exe`, "bash"}, "", false},
		{"look-alike name", foregroundWindow{`C:\x\WindowsTerminal.exe.bak`, "bash"}, "", false},
		{"process unknown (access denied or headless)", foregroundWindow{"", "bash"}, "", false},
	}
	for _, tt := range tests {
		if got := suppressedByFocus(tt.fg, tt.match); got != tt.want {
			t.Errorf("%s: suppressedByFocus = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestBaseName(t *testing.T) {
	for in, want := range map[string]string{
		`C:\a\b.exe`: "b.exe",
		"/usr/bin/x": "x",
		"plain.exe":  "plain.exe",
		"":           "",
	} {
		if got := baseName(in); got != want {
			t.Errorf("baseName(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeWindows records which Win32 operations click-to-focus used.
type fakeWindows struct {
	tab, window uintptr
	activateOK  bool
	selected    []string
	activated   []uintptr
}

func (f *fakeWindows) actions() windowActions {
	return windowActions{
		selectTab:  func(title string) uintptr { f.selected = append(f.selected, title); return f.tab },
		findWindow: func() uintptr { return f.window },
		activate:   func(hwnd uintptr) bool { f.activated = append(f.activated, hwnd); return f.activateOK },
	}
}

func TestFocusTerminal(t *testing.T) {
	t.Run("matching tab", func(t *testing.T) {
		f := &fakeWindows{tab: 7, window: 9, activateOK: true}
		if !focusTerminal("3f5f2596", f.actions()) || len(f.activated) != 1 || f.activated[0] != 7 {
			t.Fatalf("activated %v", f.activated)
		}
	})
	t.Run("no matching tab falls back to the window", func(t *testing.T) {
		f := &fakeWindows{window: 9, activateOK: true}
		if !focusTerminal("3f5f2596", f.actions()) || f.activated[0] != 9 {
			t.Fatalf("activated %v", f.activated)
		}
	})
	t.Run("no title skips tab selection", func(t *testing.T) {
		f := &fakeWindows{tab: 7, window: 9, activateOK: true}
		if !focusTerminal("", f.actions()) || len(f.selected) != 0 || f.activated[0] != 9 {
			t.Fatalf("selected %v, activated %v", f.selected, f.activated)
		}
	})
	t.Run("Windows Terminal not running", func(t *testing.T) {
		f := &fakeWindows{activateOK: true}
		if focusTerminal("3f5f2596", f.actions()) || len(f.activated) != 0 {
			t.Fatalf("activated %v", f.activated)
		}
	})
}

func TestHandleFocusURI(t *testing.T) {
	f := &fakeWindows{tab: 7, activateOK: true}
	var stderr bytes.Buffer
	if code := handleFocusURI([]string{"wsl-notify-send://focus?title=3f5f2596"}, &stderr, f.actions(), false); code != 0 {
		t.Fatalf("valid URI: code %d, %s", code, stderr.String())
	}
	if len(f.selected) != 1 || f.selected[0] != "3f5f2596" {
		t.Fatalf("selected %v", f.selected)
	}

	for _, args := range [][]string{{}, {"a", "b"}, {"https://example.com"}, {"wsl-notify-send://run?cmd=calc"}} {
		stderr.Reset()
		if code := handleFocusURI(args, &stderr, (&fakeWindows{}).actions(), false); code != 2 || stderr.Len() == 0 {
			t.Errorf("%q: code %d, stderr %q", args, code, stderr.String())
		}
	}

	// Clicking a toast when Windows Terminal is gone is not an error.
	stderr.Reset()
	if code := handleFocusURI([]string{"wsl-notify-send://focus"}, &stderr, (&fakeWindows{}).actions(), true); code != 0 {
		t.Fatalf("no terminal: code %d", code)
	}
	if !strings.Contains(stderr.String(), "no Windows Terminal window") {
		t.Fatalf("debug output = %q", stderr.String())
	}
}

func TestWindowWithTitle(t *testing.T) {
	windows := []terminalWindow{{HWND: 1, Title: "bash"}, {HWND: 2, Title: "opencode · api [3F5F2596]"}, {HWND: 3, Title: "opencode · web [3f5f2596]"}}
	for title, want := range map[string]uintptr{"3f5f2596": 2, "WEB": 3, "bash": 1, "missing": 0, "": 0} {
		if got := windowWithTitle(windows, title); got != want {
			t.Errorf("windowWithTitle(%q) = %d, want %d", title, got, want)
		}
	}
	if windowWithTitle(nil, "x") != 0 {
		t.Error("no windows matched")
	}
}

func TestChooseTerminalTab(t *testing.T) {
	windows := []terminalWindow{{HWND: 1, Title: "bash"}, {HWND: 2, Title: "opencode · api [3f5f2596]"}}

	// Fast path: the tab is already selected in a window, so UI Automation
	// is never called.
	uiaCalled := false
	noUIA := func([]uintptr, string) uintptr { uiaCalled = true; return 99 }
	if got := chooseTerminalTab(windows, "3f5f2596", noUIA, time.Second); got != 2 || uiaCalled {
		t.Fatalf("fast path: got %d, UI Automation called %v; want 2 without UI Automation", got, uiaCalled)
	}

	// Otherwise UI Automation gets every window handle and the title.
	var gotHandles []uintptr
	var gotTitle string
	viaUIA := func(handles []uintptr, title string) uintptr { gotHandles, gotTitle = handles, title; return 1 }
	if got := chooseTerminalTab(windows, "htop", viaUIA, time.Second); got != 1 || !slices.Equal(gotHandles, []uintptr{1, 2}) || gotTitle != "htop" {
		t.Fatalf("UI Automation path: got %d, handles %v, title %q", got, gotHandles, gotTitle)
	}

	// A hanging UI Automation search is cut off by the timeout.
	block := make(chan struct{})
	defer close(block)
	hang := func([]uintptr, string) uintptr { <-block; return 1 }
	start := time.Now()
	if got := chooseTerminalTab(windows, "htop", hang, 50*time.Millisecond); got != 0 {
		t.Fatalf("timed-out UI Automation returned %d, want 0", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
}
