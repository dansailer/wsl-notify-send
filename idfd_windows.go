//go:build windows

package main

import "syscall"

// writeFD writes to a file descriptor (a Windows handle) owned by the caller.
// It uses the raw handle, so nothing wraps it in an *os.File that probes or
// closes it. On Windows that matters: a closed handle's value can be reused,
// and os.NewFile would then operate on, and its finalizer could close, a
// handle owned by the Go runtime.
func writeFD(fd int, p []byte) (int, error) {
	return syscall.Write(syscall.Handle(fd), p)
}
