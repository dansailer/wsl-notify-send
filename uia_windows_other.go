//go:build windows && !(amd64 || arm64)

package main

// selectTabWithUIA is not available on 32-bit Windows (see uia_windows.go);
// click-to-focus then still selects an already active tab and otherwise
// focuses the most recent Windows Terminal window.
func selectTabWithUIA([]uintptr, string) uintptr { return 0 }
