//go:build windows

package main

import "os"

func main() {
	os.Exit(runWindows(os.Args[1:]))
}
