//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// toastScript shows a toast through the WinRT API that Windows PowerShell can
// use without any extra modules. The payload and app ID are passed through the
// environment, so notification text never becomes part of a command line or
// script. It also registers the app ID under HKCU so Windows shows the app
// name on the toast and in the notification centre.
const toastScript = `$ErrorActionPreference = 'Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.UI.Notifications.ToastNotification, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$appID = $env:WSL_NOTIFY_SEND_APP_ID
try {
  $key = 'HKCU:\Software\Classes\AppUserModelId\' + $appID
  if (-not (Test-Path -LiteralPath $key)) { New-Item -Path $key -Force | Out-Null }
  if ((Get-ItemProperty -LiteralPath $key -Name DisplayName -ErrorAction SilentlyContinue).DisplayName -ne $appID) {
    New-ItemProperty -LiteralPath $key -Name DisplayName -Value $appID -PropertyType String -Force | Out-Null
  }
} catch { }
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml($env:WSL_NOTIFY_SEND_TOAST_XML)
$toast = New-Object Windows.UI.Notifications.ToastNotification $xml
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appID).Show($toast)
`

const (
	envToastXML = "WSL_NOTIFY_SEND_TOAST_XML"
	envAppID    = "WSL_NOTIFY_SEND_APP_ID"
)

// powershellPath finds Windows PowerShell 5.1, which ships with every
// supported Windows version, without relying on PATH.
func powershellPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = os.Getenv("windir")
	}
	if root != "" {
		candidate := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if path, err := exec.LookPath("powershell.exe"); err == nil {
		return path
	}
	return "powershell.exe"
}

var runToastScript = func(appID, xml string) error {
	cmd := exec.Command(powershellPath(), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", toastScript)
	cmd.Env = toastEnv(os.Environ(), xml, appID)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("powershell: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// toastEnv returns environ with the payload variables set. Existing entries
// with the same names are dropped, because Windows uses the first occurrence.
func toastEnv(environ []string, xml, appID string) []string {
	env := make([]string, 0, len(environ)+2)
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, envToastXML) || strings.EqualFold(name, envAppID) {
			continue
		}
		env = append(env, entry)
	}
	return append(env, envToastXML+"="+xml, envAppID+"="+appID)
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

	xml := toastXML(request.Summary, request.Body, icon, request.ExpireTime > 10000, request.Urgency != "critical")
	if err := runToastScript(registrySafeAppID(request.AppName), xml); err != nil {
		return fmt.Errorf("could not show Windows toast: %w", err)
	}
	if staged {
		// Give the Windows broker time to consume a staged image before cleanup.
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// runWindows handles the plugin options (which must run on the Linux side)
// and otherwise shows the toast.
func runWindows(args []string) int {
	if action, _, _ := parsePluginCommand(args); action != pluginNone {
		fmt.Fprintln(os.Stderr, "notify-send: run the OpenCode plugin options in WSL with notify-send, not with notify-send.exe")
		return 2
	}
	return run(args, os.Stdout, os.Stderr)
}
