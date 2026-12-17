//go:build windows

package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Minimal COM and Windows Runtime (WinRT) plumbing on top of the standard
// library, used for toasts (winrt_windows.go) and for selecting Windows
// Terminal tabs (uia_windows.go). combase.dll, ole32.dll and oleaut32.dll are
// KnownDLLs, so Windows always loads them from System32.
//
// Every COM call goes through syscall.SyscallN or LazyProc.Call directly,
// with any uintptr(unsafe.Pointer(...)) conversion written inside the call.
// Only then does the compiler keep the pointed-to Go values alive and in
// place for the duration of the call (rule 4 of the unsafe.Pointer docs).
var (
	combase  = syscall.NewLazyDLL("combase.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	oleaut32 = syscall.NewLazyDLL("oleaut32.dll")

	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoUninitialize         = combase.NewProc("RoUninitialize")
	procRoActivateInstance     = combase.NewProc("RoActivateInstance")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")

	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	procSysFreeString = oleaut32.NewProc("SysFreeString")
	procSysStringLen  = oleaut32.NewProc("SysStringLen")
)

const (
	roInitMultithreaded = 1          // RO_INIT_MULTITHREADED
	coinitMultithreaded = 0          // COINIT_MULTITHREADED
	clsctxInprocServer  = 1          // CLSCTX_INPROC_SERVER
	rpcEChangedMode     = 0x80010106 // RPC_E_CHANGED_MODE: the thread already has another apartment

	// IUnknown vtable slots, shared by every COM and WinRT interface.
	// IInspectable adds GetIids, GetRuntimeClassName and GetTrustLevel
	// (slots 3-5), so WinRT interface methods start at slot 6.
	slotQueryInterface = 0
	slotRelease        = 2
)

// comObject is a COM interface pointer: an object whose first field points
// to its vtable. Slot indexes come from the Windows SDK headers.
type comObject struct {
	vtbl *[64]uintptr
}

// release calls IUnknown::Release; it accepts nil so it can be deferred
// before an error check.
func (o *comObject) release() {
	if o != nil {
		_, _, _ = syscall.SyscallN(o.vtbl[slotRelease], uintptr(unsafe.Pointer(o))) //nolint:gosec // COM this pointer
	}
}

// queryInterface calls IUnknown::QueryInterface.
func (o *comObject) queryInterface(iid *syscall.GUID) (*comObject, error) {
	var out *comObject
	hr, _, _ := syscall.SyscallN(o.vtbl[slotQueryInterface], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))) //nolint:gosec // COM call
	if err := hresultError("QueryInterface", hr); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("QueryInterface returned no interface")
	}
	return out, nil
}

// failed reports whether a COM return value is a failure HRESULT, which has
// the sign bit of the 32-bit value set.
func failed(hr uintptr) bool {
	return hr&0x80000000 != 0
}

// hresultError turns a failure HRESULT into an error that carries the
// system message and the hexadecimal code.
func hresultError(op string, hr uintptr) error {
	if !failed(hr) {
		return nil
	}
	code := syscall.Errno(hr & 0xFFFFFFFF)
	return fmt.Errorf("%s: %w (HRESULT 0x%08X)", op, code, uintptr(code))
}

// findProcs loads the given DLL functions, so a missing one becomes an
// error instead of a panic in LazyProc.Call.
func findProcs(procs ...*syscall.LazyProc) error {
	for _, proc := range procs {
		if err := proc.Find(); err != nil {
			return err
		}
	}
	return nil
}

// initApartment initialises COM or WinRT on the calling OS thread, which the
// caller must lock with runtime.LockOSThread. RPC_E_CHANGED_MODE means the
// thread already has a usable apartment of another kind; it is then left
// alone. The returned function undoes a successful initialisation.
func initApartment(name string, initialize, uninitialize *syscall.LazyProc, args ...uintptr) (func(), error) {
	hr, _, _ := initialize.Call(args...)
	// An HRESULT is 32 bits; the upper half of the return register is not
	// defined by the calling convention.
	if hr&0xFFFFFFFF == rpcEChangedMode {
		return noop, nil
	}
	if err := hresultError(name, hr); err != nil {
		return nil, err
	}
	return func() { _, _, _ = uninitialize.Call() }, nil
}

// initWinRT initialises the Windows Runtime in the multithreaded apartment.
func initWinRT() (func(), error) {
	return initApartment("RoInitialize", procRoInitialize, procRoUninitialize, roInitMultithreaded)
}

// initCOM initialises COM in the multithreaded apartment, which UI
// Automation clients should use.
func initCOM() (func(), error) {
	return initApartment("CoInitializeEx", procCoInitializeEx, procCoUninitialize, 0, coinitMultithreaded)
}

// hstring is a WinRT string handle. The zero value is the empty string.
type hstring uintptr

// newHString copies s into a new HSTRING, which the caller must free.
func newHString(s string) (hstring, error) {
	text, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h hstring
	hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&h))) //nolint:gosec // UTF-16 buffer without the terminator, and the out handle
	if err := hresultError("WindowsCreateString", hr); err != nil {
		return 0, err
	}
	return h, nil
}

// free calls WindowsDeleteString, which accepts the empty string.
func (h hstring) free() {
	if h != 0 {
		_, _, _ = procWindowsDeleteString.Call(uintptr(h))
	}
}

// bstrToString copies a BSTR returned by a COM call and frees it.
func bstrToString(b *uint16) string {
	if b == nil {
		return ""
	}
	defer func() { _, _, _ = procSysFreeString.Call(uintptr(unsafe.Pointer(b))) }() //nolint:gosec // BSTR owned by the caller
	n, _, _ := procSysStringLen.Call(uintptr(unsafe.Pointer(b)))                    //nolint:gosec // BSTR length prefix
	return string(utf16.Decode(unsafe.Slice(b, n)))                                 //nolint:gosec // n UTF-16 units of the BSTR
}

// parseGUID parses the registry form of a GUID, with or without braces.
func parseGUID(s string) (syscall.GUID, error) {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	parts := strings.Split(s, "-")
	if len(parts) != 5 || len(parts[0]) != 8 || len(parts[1]) != 4 || len(parts[2]) != 4 || len(parts[3]) != 4 || len(parts[4]) != 12 {
		return syscall.GUID{}, fmt.Errorf("invalid GUID %q", s)
	}
	b, err := hex.DecodeString(strings.Join(parts, ""))
	if err != nil {
		return syscall.GUID{}, fmt.Errorf("invalid GUID %q: %w", s, err)
	}
	g := syscall.GUID{
		Data1: uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]),
		Data2: uint16(b[4])<<8 | uint16(b[5]),
		Data3: uint16(b[6])<<8 | uint16(b[7]),
	}
	copy(g.Data4[:], b[8:])
	return g, nil
}

// mustGUID parses a GUID constant at start-up.
func mustGUID(s string) syscall.GUID {
	g, err := parseGUID(s)
	if err != nil {
		panic(err)
	}
	return g
}
