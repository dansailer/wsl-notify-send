//go:build windows

package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// toastScript shows a toast through the WinRT API that Windows PowerShell can
// use without any extra modules. The payload and app ID are passed through the
// environment, so notification text never becomes part of a command line or
// script. It also registers the app ID under HKCU so Windows shows the app
// name on the toast and in the notification centre. With --focus-on-click it
// also registers the per-user wsl-notify-send: URL protocol that handles
// clicks; failing registrations never stop the toast.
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
$command = $env:WSL_NOTIFY_SEND_PROTOCOL_COMMAND
if ($command) {
  try {
    $key = 'HKCU:\Software\Classes\wsl-notify-send'
    $commandKey = $key + '\shell\open\command'
    if ((Get-ItemProperty -LiteralPath $commandKey -Name '(default)' -ErrorAction SilentlyContinue).'(default)' -ne $command) {
      foreach ($path in @($key, ($key + '\shell'), ($key + '\shell\open'), $commandKey)) {
        if (-not (Test-Path -LiteralPath $path)) { New-Item -Path $path | Out-Null }
      }
      Set-ItemProperty -LiteralPath $key -Name '(default)' -Value 'URL:wsl-notify-send'
      Set-ItemProperty -LiteralPath $key -Name 'URL Protocol' -Value ''
      Set-ItemProperty -LiteralPath $commandKey -Name '(default)' -Value $command
    }
  } catch { }
}
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml($env:WSL_NOTIFY_SEND_TOAST_XML)
$toast = New-Object Windows.UI.Notifications.ToastNotification $xml
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appID).Show($toast)
`

const (
	envToastXML        = "WSL_NOTIFY_SEND_TOAST_XML"
	envAppID           = "WSL_NOTIFY_SEND_APP_ID"
	envProtocolCommand = "WSL_NOTIFY_SEND_PROTOCOL_COMMAND"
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
		if _, err := os.Stat(candidate); err == nil { //nolint:gosec // fixed path under the Windows directory
			return candidate
		}
	}
	if path, err := exec.LookPath("powershell.exe"); err == nil {
		return path
	}
	return "powershell.exe"
}

// runToastScript shows the toast. protocol is the click handler command to
// register, or empty.
var runToastScript = func(appID, xml, protocol string) error {
	cmd := exec.Command(powershellPath(), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", toastScript) //nolint:gosec // fixed script; the payload is passed in the environment
	cmd.Env = withEnv(os.Environ(), map[string]string{envToastXML: xml, envAppID: appID, envProtocolCommand: protocol})
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("powershell: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// withEnv returns environ with vars set, in sorted order. Existing entries
// with the same names (in any case) are dropped, because Windows uses the
// first occurrence.
func withEnv(environ []string, vars map[string]string) []string {
	names := slices.Sorted(maps.Keys(vars))
	env := make([]string, 0, len(environ)+len(names))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.ContainsFunc(names, func(v string) bool { return strings.EqualFold(v, name) }) {
			env = append(env, entry)
		}
	}
	for _, name := range names {
		env = append(env, name+"="+vars[name])
	}
	return env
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
	if err := runToastScript(registrySafeAppID(request.AppName), t.xml(), protocol); err != nil {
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
