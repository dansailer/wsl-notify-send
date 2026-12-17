//go:build !windows

package main

import "syscall"

// writeFD writes to a file descriptor owned by the caller, without wrapping
// it in an *os.File that could close it.
func writeFD(fd int, p []byte) (int, error) {
	return syscall.Write(fd, p)
}
