package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func isolateCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("HOME", dir)
	return dir
}

func TestResolveIconUsesEmbeddedDefaultIcon(t *testing.T) {
	isolateCache(t)
	t.Setenv(iconOverrideEnv, "")

	path, staged, cleanup, err := resolveIcon(notificationRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if staged {
		t.Fatal("default icon must not be a temporary file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, defaultIconPNG) {
		t.Fatal("default icon content differs from embedded icon")
	}

	again, _, _, err := resolveIcon(notificationRequest{})
	if err != nil || again != path {
		t.Fatalf("second call path = %q, %v; want %q", again, err, path)
	}
	cleanup()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("default icon removed by cleanup: %v", err)
	}
}

func TestResolveIconPrefersExplicitIconOverDefault(t *testing.T) {
	isolateCache(t)
	path, staged, cleanup, err := resolveIcon(notificationRequest{Icon: "dialog-warning"})
	defer cleanup()
	if err != nil || staged || path != "dialog-warning" {
		t.Fatalf("resolveIcon = %q, %v, %v", path, staged, err)
	}

	path, _, cleanup, err = resolveIcon(notificationRequest{AppIcon: "app-icon-name"})
	defer cleanup()
	if err != nil || path != "app-icon-name" {
		t.Fatalf("app icon = %q, %v", path, err)
	}
}

func TestResolveIconOverride(t *testing.T) {
	isolateCache(t)

	t.Setenv(iconOverrideEnv, "none")
	path, _, cleanup, err := resolveIcon(notificationRequest{})
	defer cleanup()
	if err != nil || path != "" {
		t.Fatalf("none override = %q, %v", path, err)
	}

	custom := filepath.Join(t.TempDir(), "custom.png")
	if err := os.WriteFile(custom, []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(iconOverrideEnv, custom)
	path, staged, cleanup, err := resolveIcon(notificationRequest{})
	if err != nil || !staged {
		t.Fatalf("custom override = %q, staged %v, %v", path, staged, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "custom" {
		t.Fatalf("custom override content = %q", data)
	}
	cleanup()

	// An explicit -i still wins over the override.
	path, _, cleanup, err = resolveIcon(notificationRequest{Icon: "explicit-name"})
	defer cleanup()
	if err != nil || path != "explicit-name" {
		t.Fatalf("explicit icon = %q, %v", path, err)
	}
}
