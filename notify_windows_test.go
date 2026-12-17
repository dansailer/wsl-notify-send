//go:build windows

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type pushedToast struct {
	appID string
	xml   string
}

func replaceToastRunner(t *testing.T, run func(appID, xml, protocol string) error) {
	t.Helper()
	original := runToastScript
	runToastScript = run
	t.Cleanup(func() { runToastScript = original })
}

func isolateIconCache(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv(iconOverrideEnv, "")
}

func TestSendWindowsNotificationMapsRequestAndCleansIcon(t *testing.T) {
	isolateIconCache(t)
	source := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(source, []byte("png test content"), 0o600); err != nil {
		t.Fatal(err)
	}

	var pushed *pushedToast
	replaceToastRunner(t, func(appID, xml, _ string) error {
		pushed = &pushedToast{appID, xml}
		return nil
	})

	err := sendWindowsNotification(notificationRequest{
		AppName:    "mise",
		Summary:    "Conflict detected",
		Body:       "Run mise dot status",
		AppIcon:    source,
		Urgency:    "critical",
		ExpireTime: 15000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pushed == nil {
		t.Fatal("toast was not pushed")
	}
	if pushed.appID != "mise" {
		t.Fatalf("app ID = %q", pushed.appID)
	}
	for _, want := range []string{"<text>Conflict detected</text>", "<text>Run mise dot status</text>", `duration="long"`, "Notification.Default", "<image "} {
		if !strings.Contains(pushed.xml, want) {
			t.Fatalf("toast XML missing %q: %s", want, pushed.xml)
		}
	}
	if strings.Contains(pushed.xml, source) {
		t.Fatal("icon was not staged")
	}
	staged := iconFromXML(t, pushed.xml)
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged icon still exists: %v", err)
	}
}

func iconFromXML(t *testing.T, xml string) string {
	t.Helper()
	_, rest, ok := strings.Cut(xml, `src="`)
	if !ok {
		t.Fatalf("no icon in %s", xml)
	}
	path, _, _ := strings.Cut(rest, `"`)
	return path
}

func TestSendWindowsNotificationUsesDefaultIcon(t *testing.T) {
	isolateIconCache(t)
	var pushed *pushedToast
	replaceToastRunner(t, func(appID, xml, _ string) error {
		pushed = &pushedToast{appID, xml}
		return nil
	})

	if err := sendWindowsNotification(notificationRequest{AppName: "Ubuntu", Summary: "Title", Urgency: "normal"}); err != nil {
		t.Fatal(err)
	}
	icon := iconFromXML(t, pushed.xml)
	data, err := os.ReadFile(icon)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, defaultIconPNG) {
		t.Fatal("default icon content differs from embedded icon")
	}
	if _, err := os.Stat(icon); err != nil {
		t.Fatalf("default icon should stay in place: %v", err)
	}
	if !strings.Contains(pushed.xml, `<audio silent="true"/>`) || !strings.Contains(pushed.xml, `duration="short"`) {
		t.Fatalf("normal toast = %s", pushed.xml)
	}
}

func TestSendWindowsNotificationHonoursIconOverride(t *testing.T) {
	isolateIconCache(t)
	var pushed *pushedToast
	replaceToastRunner(t, func(appID, xml, _ string) error {
		pushed = &pushedToast{appID, xml}
		return nil
	})

	t.Setenv(iconOverrideEnv, "none")
	if err := sendWindowsNotification(notificationRequest{Summary: "Title"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pushed.xml, "<image") {
		t.Fatalf("icon none still shows an icon: %s", pushed.xml)
	}

	custom := filepath.Join(t.TempDir(), "custom.png")
	if err := os.WriteFile(custom, []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(iconOverrideEnv, custom)
	if err := sendWindowsNotification(notificationRequest{Summary: "Title"}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(iconFromXML(t, pushed.xml)); err == nil {
		t.Fatalf("staged override should be removed, still readable: %q", got)
	}
	if !strings.Contains(pushed.xml, "<image") {
		t.Fatalf("override icon missing: %s", pushed.xml)
	}

	t.Setenv(iconOverrideEnv, filepath.Join(t.TempDir(), "missing.png"))
	if err := sendWindowsNotification(notificationRequest{Summary: "Title"}); err == nil {
		t.Fatal("missing override icon did not fail")
	}
}

func TestSendWindowsNotificationWrapsPushError(t *testing.T) {
	isolateIconCache(t)
	wantErr := errors.New("toast unavailable")
	replaceToastRunner(t, func(string, string, string) error { return wantErr })

	err := sendWindowsNotification(notificationRequest{Summary: "Title"})
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "could not show Windows toast") {
		t.Fatalf("error = %v", err)
	}
}

func TestRegistrySafeAppID(t *testing.T) {
	for in, want := range map[string]string{
		"Ubuntu-24.04": "Ubuntu-24.04",
		`evil\key`:     "evil_key",
		"a/b":          "a_b",
		"   ":          fallbackAppName,
	} {
		if got := registrySafeAppID(in); got != want {
			t.Errorf("registrySafeAppID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWithEnvOverridesExistingVariables(t *testing.T) {
	got := withEnv([]string{"PATH=/bin", "wsl_notify_send_toast_xml=old", envAppID + "=old"}, map[string]string{envToastXML: "<toast/>", envAppID: "Ubuntu"})
	want := []string{"PATH=/bin", envAppID + "=Ubuntu", envToastXML + "=<toast/>"}
	if !slices.Equal(got, want) {
		t.Fatalf("withEnv() = %q, want %q", got, want)
	}
}

func TestSendWindowsNotificationFocusOnClick(t *testing.T) {
	isolateIconCache(t)
	var xml, protocol string
	replaceToastRunner(t, func(_, x, p string) error { xml, protocol = x, p; return nil })

	if err := sendWindowsNotification(notificationRequest{Summary: "Done", FocusOnClick: true, MatchTitle: "3f5f2596"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xml, `activationType="protocol" launch="wsl-notify-send://focus?title=3f5f2596"`) {
		t.Fatalf("toast XML = %s", xml)
	}
	exe, _ := os.Executable()
	if !strings.Contains(protocol, `"`+exe+`" --handle-uri "%1"`) {
		t.Fatalf("protocol command = %q", protocol)
	}

	if err := sendWindowsNotification(notificationRequest{Summary: "Done"}); err != nil {
		t.Fatal(err)
	}
	if protocol != "" || strings.Contains(xml, "launch=") {
		t.Fatalf("without --focus-on-click: protocol %q, xml %s", protocol, xml)
	}
}

func TestProtocolCommandUsesHeadlessConsoleHost(t *testing.T) {
	root := t.TempDir()
	t.Setenv("SystemRoot", root)
	if got := protocolCommand(); strings.Contains(got, "conhost") || !strings.HasSuffix(got, `--handle-uri "%1"`) {
		t.Fatalf("without conhost.exe: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "System32"), 0o755); err != nil {
		t.Fatal(err)
	}
	conhost := filepath.Join(root, "System32", "conhost.exe")
	if err := os.WriteFile(conhost, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := protocolCommand(); !strings.HasPrefix(got, `"`+conhost+`" --headless "`) {
		t.Fatalf("with conhost.exe: %q", got)
	}
}

func TestRunWindowsHandleURIRejectsInvalidInput(t *testing.T) {
	for _, args := range [][]string{{"--handle-uri"}, {"--handle-uri", "https://example.com"}, {"--handle-uri", "wsl-notify-send://focus", "extra"}} {
		if code := runWindows(args); code != 2 {
			t.Errorf("runWindows(%q) = %d, want 2", args, code)
		}
	}
}

func TestWin32HelpersFailOpen(t *testing.T) {
	// These must never panic, whatever window (if any) has focus on the test machine.
	_, _ = foregroundWindowInfo()
	if isTerminalWindow(0) || activateWindow(0) {
		t.Fatal("handle 0 treated as a Windows Terminal window")
	}
	if hwnd := findTerminalWindow(); hwnd != 0 && !isTerminalWindow(hwnd) {
		t.Fatalf("findTerminalWindow returned a non-terminal window %d", hwnd)
	}
}

func TestPowerShellScriptsParse(t *testing.T) {
	const check = `$errors = $null; [System.Management.Automation.Language.Parser]::ParseInput($env:SCRIPT_TO_CHECK, [ref]$null, [ref]$errors) | Out-Null; if ($errors) { $errors | ForEach-Object { $_.Message }; exit 1 }`
	for name, script := range map[string]string{"toast": toastScript, "select tab": selectTabScript} {
		cmd := exec.Command(powershellPath(), "-NoProfile", "-NonInteractive", "-Command", check)
		cmd.Env = withEnv(os.Environ(), map[string]string{"SCRIPT_TO_CHECK": script})
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s script: %v: %s", name, err, out)
		}
	}
}

func TestRunWindowsRejectsPluginOptions(t *testing.T) {
	for _, flag := range []string{"--install-opencode-plugin", "--install-opencode-v1-plugin", "--uninstall-opencode-v1-plugin", "--print-opencode-v1-plugin"} {
		if code := runWindows([]string{flag}); code != 2 {
			t.Fatalf("runWindows(%s) = %d, want 2", flag, code)
		}
	}
}
