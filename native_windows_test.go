//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Tests for the native COM, WinRT, registry and window helpers. They call the
// real Windows APIs, so they run on the windows-2022 CI runner.

var (
	procWindowsGetStringRawBuffer = combase.NewProc("WindowsGetStringRawBuffer")
	procSysAllocString            = oleaut32.NewProc("SysAllocString")
	procRegDeleteTreeW            = advapi32.NewProc("RegDeleteTreeW")
	procGetDesktopWindow          = user32.NewProc("GetDesktopWindow")
)

func TestParseGUID(t *testing.T) {
	got, err := parseGUID("{04124B20-82C6-4229-B109-FD9ED4662B53}")
	if err != nil {
		t.Fatal(err)
	}
	want := syscall.GUID{Data1: 0x04124b20, Data2: 0x82c6, Data3: 0x4229, Data4: [8]byte{0xb1, 0x09, 0xfd, 0x9e, 0xd4, 0x66, 0x2b, 0x53}}
	if got != want || iidIToastNotificationFactory != want {
		t.Fatalf("parseGUID = %+v, iidIToastNotificationFactory = %+v, want %+v", got, iidIToastNotificationFactory, want)
	}
	for _, bad := range []string{"", "30cbe57d-d9d0-452a-ab13", "30cbe57d-d9d0-452a-ab13-7ac5ac4825eg", "30cbe57dd9d0-452a-ab13-7ac5ac4825ee-"} {
		if _, err := parseGUID(bad); err == nil {
			t.Errorf("parseGUID(%q) accepted an invalid GUID", bad)
		}
	}
}

func TestHResultError(t *testing.T) {
	if failed(0) || failed(1) || hresultError("op", 1) != nil {
		t.Fatal("S_OK or S_FALSE treated as failure")
	}
	err := hresultError("LoadXml", 0x80004005) // E_FAIL
	var errno syscall.Errno
	if !failed(0x80004005) || !errors.As(err, &errno) || !strings.Contains(err.Error(), "LoadXml") || !strings.Contains(err.Error(), "0x80004005") {
		t.Fatalf("hresultError = %v", err)
	}
}

// foreignUTF16 reinterprets an address returned by Windows (memory the Go
// runtime does not manage) as a UTF-16 pointer.
func foreignUTF16(p uintptr) *uint16 {
	return *(**uint16)(unsafe.Pointer(&p))
}

func hstringText(t *testing.T, h hstring) string {
	t.Helper()
	var n uint32
	p, _, _ := procWindowsGetStringRawBuffer.Call(uintptr(h), uintptr(unsafe.Pointer(&n)))
	if p == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(foreignUTF16(p), n))
}

func TestHString(t *testing.T) {
	for _, s := range []string{"Windows.Data.Xml.Dom.XmlDocument", "Grüezi 👋", ""} {
		h, err := newHString(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := hstringText(t, h); got != s {
			t.Errorf("HSTRING %q reads back as %q", s, got)
		}
		h.free()
	}
	if _, err := newHString("a\x00b"); err == nil {
		t.Fatal("string with NUL accepted")
	}
}

func TestBSTRToString(t *testing.T) {
	text, _ := syscall.UTF16PtrFromString("Tab · [3f5f2596]")
	b, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(text)))
	if b == 0 {
		t.Fatal("SysAllocString failed")
	}
	if got := bstrToString(foreignUTF16(b)); got != "Tab · [3f5f2596]" {
		t.Fatalf("bstrToString = %q", got)
	}
	if bstrToString(nil) != "" {
		t.Fatal("nil BSTR is not empty")
	}
}

// onLockedThread runs f on a fresh, locked OS thread, so apartment changes
// cannot leak into other tests.
func onLockedThread(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // never unlocked: the thread exits with the goroutine
		f()
	}()
	<-done
}

func TestApartmentInitialisation(t *testing.T) {
	onLockedThread(t, func() {
		uninit, err := initWinRT()
		if err != nil {
			t.Error(err)
			return
		}
		nested, err := initWinRT() // S_FALSE: already initialised
		if err != nil {
			t.Error(err)
		} else {
			nested()
		}
		again, err := initCOM() // same multithreaded apartment
		if err != nil {
			t.Error(err)
		} else {
			again()
		}
		uninit()
	})
	onLockedThread(t, func() {
		const coinitApartmentThreaded = 2
		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
		if failed(hr) {
			t.Errorf("CoInitializeEx(STA): %v", hresultError("CoInitializeEx", hr))
			return
		}
		defer func() { _, _, _ = procCoUninitialize.Call() }()
		// An STA thread reports RPC_E_CHANGED_MODE, which must not be an error.
		for name, initialise := range map[string]func() (func(), error){"WinRT": initWinRT, "COM": initCOM} {
			uninit, err := initialise()
			if err != nil {
				t.Errorf("%s on an STA thread: %v", name, err)
				continue
			}
			uninit()
		}
	})
}

func TestWinRTToastObjects(t *testing.T) {
	onLockedThread(t, func() {
		uninit, err := initWinRT()
		if err != nil {
			t.Error(err)
			return
		}
		defer uninit()

		if _, err := loadXMLDocument("<toast><visual"); err == nil {
			t.Error("LoadXml accepted invalid XML")
		}
		doc, err := loadXMLDocument(toast{Title: "Title", Body: "Body"}.xml())
		if err != nil {
			t.Error(err)
			return
		}
		defer doc.release()
		notification, err := newToastNotification(doc)
		if err != nil {
			t.Error(err)
			return
		}
		defer notification.release()
		notifier, err := newToastNotifier("wsl-notify-send tests")
		if err != nil {
			t.Error(err)
			return
		}
		notifier.release()
	})
}

func TestShowWinRTToast(t *testing.T) {
	// The CI session may not be allowed to show toasts, so only the absence
	// of a crash is required; the error is logged.
	err := showWinRTToast("wsl-notify-send tests", toast{Title: "wsl-notify-send test", Silent: true}.xml())
	t.Logf("showWinRTToast: %v", err)
}

func scratchRegistryRoot(t *testing.T) string {
	t.Helper()
	root := fmt.Sprintf(`Software\wsl-notify-send-test-%d`, time.Now().UnixNano())
	original := registryClassesRoot
	registryClassesRoot = root
	t.Cleanup(func() {
		registryClassesRoot = original
		p, _ := syscall.UTF16PtrFromString(root)
		_, _, _ = procRegDeleteTreeW.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(p)))
	})
	return root
}

func readUserRegistryString(t *testing.T, path, name string) string {
	t.Helper()
	p, _ := syscall.UTF16PtrFromString(path)
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, p, 0, syscall.KEY_QUERY_VALUE, &key); err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = syscall.RegCloseKey(key) }()
	n, _ := syscall.UTF16PtrFromString(name)
	value, err := registryString(key, n)
	if err != nil {
		t.Fatalf("read %s %q: %v", path, name, err)
	}
	return value
}

func TestRegistryRegistration(t *testing.T) {
	root := scratchRegistryRoot(t)

	for range 2 { // the second run finds everything in place
		if err := registerAppID("Ubuntu-24.04"); err != nil {
			t.Fatal(err)
		}
	}
	if got := readUserRegistryString(t, root+`\AppUserModelId\Ubuntu-24.04`, "DisplayName"); got != "Ubuntu-24.04" {
		t.Fatalf("DisplayName = %q", got)
	}

	for _, command := range []string{`"C:\a\notify-send.exe" --handle-uri "%1"`, `"C:\b\notify-send.exe" --handle-uri "%1"`} {
		if err := registerProtocol(command); err != nil {
			t.Fatal(err)
		}
		key := root + `\wsl-notify-send`
		if got := readUserRegistryString(t, key, ""); got != "URL:wsl-notify-send" {
			t.Fatalf("(default) = %q", got)
		}
		if got := readUserRegistryString(t, key, "URL Protocol"); got != "" {
			t.Fatalf("URL Protocol = %q", got)
		}
		if got := readUserRegistryString(t, key+`\shell\open\command`, ""); got != command {
			t.Fatalf("command = %q, want %q", got, command)
		}
	}
}

func TestWindowsTerminalWindowList(t *testing.T) {
	for _, w := range listTerminalWindows() {
		if !isTerminalWindow(w.HWND) {
			t.Fatalf("listTerminalWindows returned a non-terminal window %d", w.HWND)
		}
	}
	if hwnd := selectTerminalTab("wsl-notify-send no such tab"); hwnd != 0 {
		t.Fatalf("selectTerminalTab matched a tab that does not exist: %d", hwnd)
	}
}

func TestSelectTabWithUIAFailsSafely(t *testing.T) {
	if selectTabWithUIA(nil, "x") != 0 || selectTabWithUIA([]uintptr{1}, "") != 0 {
		t.Fatal("empty input selected a tab")
	}
	// The desktop is not a Windows Terminal window, but walking its tree
	// exercises every UI Automation call except Select.
	desktop, _, _ := procGetDesktopWindow.Call()
	result := make(chan uintptr, 1)
	go func() { result <- selectTabWithUIA([]uintptr{desktop}, "wsl-notify-send no such tab 9f1c") }()
	select {
	case hwnd := <-result:
		if hwnd != 0 {
			t.Fatalf("selectTabWithUIA matched a tab that does not exist: %d", hwnd)
		}
	case <-time.After(30 * time.Second):
		t.Log("UI Automation search of the desktop did not finish within 30 s")
	}
}
