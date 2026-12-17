//go:build !windows

package main

// foregroundWindowInfo has no foreground window to report outside Windows,
// so --skip-if-focused never suppresses a toast there.
func foregroundWindowInfo() (foregroundWindow, bool) {
	return foregroundWindow{}, false
}
