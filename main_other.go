//go:build !linux && !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "notify-send: unsupported platform; run the WSL notify-send or notify-send.exe")
	os.Exit(3)
}
