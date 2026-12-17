//go:build windows

package main

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// Per-user registry registrations through advapi32.dll (a KnownDLL). The
// standard library's syscall package has RegQueryValueEx and RegCloseKey but
// not RegCreateKeyEx or RegSetValueEx.
var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegCreateKeyExW = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
)

// registryClassesRoot is the per-user class registration key under
// HKEY_CURRENT_USER. Tests point it at a scratch key.
var registryClassesRoot = `Software\Classes`

// registerAppID registers the app ID so Windows shows the app name on the
// toast and in the notification centre.
func registerAppID(appID string) error {
	return setUserRegistryString(registryClassesRoot+`\AppUserModelId\`+appID, "DisplayName", appID)
}

// registerProtocol registers the per-user wsl-notify-send: URL protocol that
// handles toast clicks with command.
func registerProtocol(command string) error {
	key := registryClassesRoot + `\` + focusScheme
	return errors.Join(
		setUserRegistryString(key, "", "URL:"+focusScheme),
		setUserRegistryString(key, "URL Protocol", ""),
		setUserRegistryString(key+`\shell\open\command`, "", command),
	)
}

// setUserRegistryString sets the REG_SZ value name ("" for the default value)
// of HKEY_CURRENT_USERpath, creating missing keys. It writes only when the
// value is missing or different.
func setUserRegistryString(path, name, value string) error {
	if err := findProcs(procRegCreateKeyExW, procRegSetValueExW); err != nil {
		return err
	}
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	data, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}

	var key syscall.Handle
	status, _, _ := procRegCreateKeyExW.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(pathPtr)), 0, 0, 0, syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&key)), 0) //nolint:gosec // key path and out handle
	if status != 0 {
		return fmt.Errorf(`could not open HKCU\%s: %w`, path, syscall.Errno(status))
	}
	defer func() { _ = syscall.RegCloseKey(key) }()

	if current, err := registryString(key, namePtr); err == nil && current == value {
		return nil
	}
	status, _, _ = procRegSetValueExW.Call(uintptr(key), uintptr(unsafe.Pointer(namePtr)), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2)) //nolint:gosec // value name and UTF-16 data with terminator
	if status != 0 {
		return fmt.Errorf(`could not set HKCU\%s %q: %w`, path, name, syscall.Errno(status))
	}
	return nil
}

// registryString reads a REG_SZ value of an open key.
func registryString(key syscall.Handle, name *uint16) (string, error) {
	var valueType, size uint32
	if err := syscall.RegQueryValueEx(key, name, nil, &valueType, nil, &size); err != nil {
		return "", err
	}
	if valueType != syscall.REG_SZ {
		return "", errors.New("registry value is not a string")
	}
	buf := make([]uint16, size/2+1)
	size = uint32(len(buf) * 2)                                                                                          //nolint:gosec // small buffer sized from a uint32
	if err := syscall.RegQueryValueEx(key, name, nil, &valueType, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil { //nolint:gosec // UTF-16 buffer
		return "", err
	}
	return syscall.UTF16ToString(buf), nil
}
