//go:build windows && (amd64 || arm64)

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

// Selecting a Windows Terminal tab through the native UI Automation client
// (IUIAutomation), instead of .NET's UIAutomationClient in Windows PowerShell.
// CLSID, IIDs, property and pattern IDs and vtable slots are from the Windows
// SDK header UIAutomationClient.h; these interfaces derive from IUnknown, so
// their own methods start at slot 3.
//
// IUIAutomation::CreatePropertyCondition takes a VARIANT by value. On amd64
// and arm64 Windows a 24-byte struct argument is passed as a pointer to a
// caller-owned copy, which is what this file does; 32-bit Windows would need
// the struct spread over the stack, so uia_windows_other.go skips UI
// Automation there.

const (
	slotUIAutomationElementFromHandle              = 6  // IUIAutomation::ElementFromHandle(UIA_HWND, IUIAutomationElement**)
	slotUIAutomationCreatePropertyCondition        = 23 // IUIAutomation::CreatePropertyCondition(PROPERTYID, VARIANT, IUIAutomationCondition**)
	slotElementFindAll                             = 6  // IUIAutomationElement::FindAll(TreeScope, IUIAutomationCondition*, IUIAutomationElementArray**)
	slotElementGetCurrentPatternAs                 = 14 // IUIAutomationElement::GetCurrentPatternAs(PATTERNID, REFIID, void**)
	slotElementGetCurrentName                      = 23 // IUIAutomationElement::get_CurrentName(BSTR*)
	slotElementArrayGetLength                      = 3  // IUIAutomationElementArray::get_Length(int*)
	slotElementArrayGetElement                     = 4  // IUIAutomationElementArray::GetElement(int, IUIAutomationElement**)
	slotSelectionItemPatternSelect                 = 3  // IUIAutomationSelectionItemPattern::Select()
	treeScopeDescendants                           = 0x4
	uiaControlTypePropertyID                       = 30003
	uiaTabItemControlTypeID                        = 50019
	uiaSelectionItemPatternID                      = 10010
	vtI4                                    uint16 = 3
)

var (
	clsidCUIAutomation                   = mustGUID("ff48dba4-60ef-4201-aa87-54103eef594e")
	iidIUIAutomation                     = mustGUID("30cbe57d-d9d0-452a-ab13-7ac5ac4825ee")
	iidIUIAutomationSelectionItemPattern = mustGUID("a8efa66a-0fda-421a-9194-38021f3578ea")
)

// variant is the 64-bit VARIANT layout: the type tag, three reserved words
// and a 16-byte union that starts at offset 8. Only VT_I4 is used here, so
// VariantClear is not needed.
type variant struct {
	vt       uint16
	reserved [3]uint16
	val      int64
	_        int64
}

// selectTabWithUIA selects the first tab, in the given Windows Terminal
// windows, whose title contains title (ignoring case), and returns the window
// that holds it, or 0.
func selectTabWithUIA(windows []uintptr, title string) uintptr {
	if len(windows) == 0 || title == "" {
		return 0
	}
	if findProcs(procCoInitializeEx, procCoUninitialize, procCoCreateInstance, procSysFreeString, procSysStringLen) != nil {
		return 0
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	uninit, err := initCOM()
	if err != nil {
		return 0
	}
	defer uninit()

	var automation *comObject
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer, uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&automation))) //nolint:gosec // CLSID, IID and out interface pointer
	if failed(hr) || automation == nil {
		return 0
	}
	defer automation.release()

	isTab := variant{vt: vtI4, val: uiaTabItemControlTypeID}
	var condition *comObject
	hr, _, _ = syscall.SyscallN(automation.vtbl[slotUIAutomationCreatePropertyCondition], uintptr(unsafe.Pointer(automation)), uiaControlTypePropertyID, uintptr(unsafe.Pointer(&isTab)), uintptr(unsafe.Pointer(&condition))) //nolint:gosec // COM call; VARIANT passed by reference
	if failed(hr) || condition == nil {
		return 0
	}
	defer condition.release()

	for _, hwnd := range windows {
		if selectTabInWindow(automation, condition, hwnd, title) {
			return hwnd
		}
	}
	return 0
}

// selectTabInWindow selects the first matching tab in one window.
func selectTabInWindow(automation, isTab *comObject, hwnd uintptr, title string) bool {
	var window *comObject
	hr, _, _ := syscall.SyscallN(automation.vtbl[slotUIAutomationElementFromHandle], uintptr(unsafe.Pointer(automation)), hwnd, uintptr(unsafe.Pointer(&window))) //nolint:gosec // COM call
	if failed(hr) || window == nil {
		return false
	}
	defer window.release()

	var tabs *comObject
	hr, _, _ = syscall.SyscallN(window.vtbl[slotElementFindAll], uintptr(unsafe.Pointer(window)), treeScopeDescendants, uintptr(unsafe.Pointer(isTab)), uintptr(unsafe.Pointer(&tabs))) //nolint:gosec // COM call
	if failed(hr) || tabs == nil {
		return false
	}
	defer tabs.release()

	var count int32
	hr, _, _ = syscall.SyscallN(tabs.vtbl[slotElementArrayGetLength], uintptr(unsafe.Pointer(tabs)), uintptr(unsafe.Pointer(&count))) //nolint:gosec // COM call
	if failed(hr) {
		return false
	}
	for i := range uintptr(max(count, 0)) {
		var tab *comObject
		hr, _, _ = syscall.SyscallN(tabs.vtbl[slotElementArrayGetElement], uintptr(unsafe.Pointer(tabs)), i, uintptr(unsafe.Pointer(&tab))) //nolint:gosec // COM call
		if failed(hr) || tab == nil {
			continue
		}
		selected := selectTabIfMatches(tab, title)
		tab.release()
		if selected {
			return true
		}
	}
	return false
}

// selectTabIfMatches selects tab when its name contains title.
func selectTabIfMatches(tab *comObject, title string) bool {
	var name *uint16
	hr, _, _ := syscall.SyscallN(tab.vtbl[slotElementGetCurrentName], uintptr(unsafe.Pointer(tab)), uintptr(unsafe.Pointer(&name))) //nolint:gosec // COM call
	if failed(hr) || !containsFold(bstrToString(name), title) {
		return false
	}
	var pattern *comObject
	hr, _, _ = syscall.SyscallN(tab.vtbl[slotElementGetCurrentPatternAs], uintptr(unsafe.Pointer(tab)), uiaSelectionItemPatternID, uintptr(unsafe.Pointer(&iidIUIAutomationSelectionItemPattern)), uintptr(unsafe.Pointer(&pattern))) //nolint:gosec // COM call
	if failed(hr) || pattern == nil {
		return false
	}
	defer pattern.release()
	hr, _, _ = syscall.SyscallN(pattern.vtbl[slotSelectionItemPatternSelect], uintptr(unsafe.Pointer(pattern))) //nolint:gosec // COM call
	return !failed(hr)
}
