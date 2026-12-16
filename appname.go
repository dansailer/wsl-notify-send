package main

import (
	"bufio"
	"os"
	"strings"
)

// fallbackAppName is used when neither WSL_DISTRO_NAME nor /etc/os-release
// provides a name.
const fallbackAppName = "WSL"

// osReleasePath is a variable so tests can point it at a fixture.
var osReleasePath = "/etc/os-release"

// defaultAppName returns the app name used when the caller passes no
// -a/--app-name: the WSL distro name from WSL_DISTRO_NAME, otherwise NAME from
// /etc/os-release, otherwise fallbackAppName.
func defaultAppName() string {
	if name := strings.TrimSpace(os.Getenv("WSL_DISTRO_NAME")); name != "" {
		return name
	}
	if name := osReleaseName(osReleasePath); name != "" {
		return name
	}
	return fallbackAppName
}

// osReleaseName reads NAME from an os-release file. notify-send.exe normally
// runs on Windows, where /etc/os-release does not exist, so this mostly
// matters when the Windows binary is not used through the WSL wrapper.
func osReleaseName(path string) string {
	file, err := os.Open(path) //nolint:gosec // fixed path or test fixture
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		value, ok := strings.CutPrefix(line, "NAME=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		return strings.TrimSpace(value)
	}
	return ""
}
