//go:build windows

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type pushedToast struct {
	appID string
	xml   string
}

func replaceToastRunner(t *testing.T, run func(appID, xml string) error) {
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
	replaceToastRunner(t, func(appID, xml string) error {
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
	replaceToastRunner(t, func(appID, xml string) error {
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
	replaceToastRunner(t, func(appID, xml string) error {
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
	replaceToastRunner(t, func(string, string) error { return wantErr })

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

func TestToastEnvOverridesExistingPayloadVariables(t *testing.T) {
	got := toastEnv([]string{"PATH=/bin", "wsl_notify_send_toast_xml=old", envAppID + "=old"}, "<toast/>", "Ubuntu")
	want := []string{"PATH=/bin", envToastXML + "=<toast/>", envAppID + "=Ubuntu"}
	if !slices.Equal(got, want) {
		t.Fatalf("toastEnv() = %q, want %q", got, want)
	}
}

func TestRunWindowsRejectsPluginOptions(t *testing.T) {
	if code := runWindows([]string{"--install-opencode-plugin"}); code != 2 {
		t.Fatalf("runWindows() = %d, want 2", code)
	}
}
