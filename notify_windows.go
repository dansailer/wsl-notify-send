//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// showToast registers the app ID (and, when protocol is set, the click
// handler command) under HKCU and shows the toast through WinRT. Failing
// registrations never stop the toast. Tests replace it.
var showToast = func(appID, xml, protocol string) error {
	err := registerAppID(appID)
	if protocol != "" {
		err = errors.Join(err, registerProtocol(protocol))
	}
	if err != nil && os.Getenv(envDebug) == "1" {
		fmt.Fprintf(os.Stderr, "notify-send: registry: %v\n", err)
	}
	return showWinRTToast(appID, xml)
}

// protocolCommand is the registry command that handles toast clicks. It runs
// this executable through a headless console host, so a click never opens a
// console window (or a Windows Terminal tab, when Windows Terminal is the
// default terminal). Without conhost.exe it runs the executable directly.
func protocolCommand() string {
	exe, err := os.Executable()
	if err != nil || strings.ContainsAny(exe, `"%`) {
		return ""
	}
	handler := `"` + exe + `" --handle-uri "%1"`
	if root := os.Getenv("SystemRoot"); root != "" {
		conhost := filepath.Join(root, "System32", "conhost.exe")
		if _, err := os.Stat(conhost); err == nil { //nolint:gosec // fixed path under the Windows directory
			return `"` + conhost + `" --headless ` + handler
		}
	}
	return handler
}

// registrySafeAppID replaces characters that cannot appear in a registry key
// name, so the app ID registration cannot fail or land in another key.
func registrySafeAppID(appID string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\\' || r == '/' || r < 0x20 {
			return '_'
		}
		return r
	}, appID)
	if strings.TrimSpace(cleaned) == "" {
		return fallbackAppName
	}
	return cleaned
}

func sendWindowsNotification(request notificationRequest) error {
	// Category, hints, actions, and D-Bus IDs are retained by the parser for
	// CLI compatibility but have no equivalent in the Windows toast API used here.
	icon, staged, cleanup, err := resolveIcon(request)
	if err != nil {
		return err
	}
	defer cleanup()

	t := toast{
		Title:  request.Summary,
		Body:   request.Body,
		Icon:   icon,
		Long:   request.ExpireTime > 10000,
		Silent: request.Urgency != "critical",
	}
	protocol := ""
	if request.FocusOnClick {
		// Without a handler command the toast simply has no click action.
		if protocol = protocolCommand(); protocol != "" {
			t.Launch = focusLaunchURI(request.MatchTitle)
		}
	}
	if err := showToast(registrySafeAppID(request.AppName), t.xml(), protocol); err != nil {
		return fmt.Errorf("could not show Windows toast: %w", err)
	}
	if staged {
		// Give the Windows broker time to consume a staged image before cleanup.
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// runWindows handles toast clicks (--handle-uri, registered by
// --focus-on-click), rejects the plugin options (which must run on the Linux
// side) and otherwise shows the toast.
func runWindows(args []string) int {
	if len(args) > 0 && args[0] == "--handle-uri" {
		return handleFocusURI(args[1:], os.Stderr, terminalWindows, os.Getenv(envDebug) == "1")
	}
	if _, action, _, _ := parsePluginCommand(args); action != pluginNone {
		fmt.Fprintln(os.Stderr, "notify-send: run the OpenCode plugin options in WSL with notify-send, not with notify-send.exe")
		return 2
	}
	return run(args, os.Stdout, os.Stderr)
}
