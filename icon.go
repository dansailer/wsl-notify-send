package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// defaultIconPNG is the original speech-bubble icon shown when the caller
// passes no -i/--icon or -n/--app-icon.
//
//go:embed assets/speech-bubble.png
var defaultIconPNG []byte

// iconOverrideEnv optionally points to an image used instead of the embedded
// default icon. The value "none" disables the default icon.
const iconOverrideEnv = "WSL_NOTIFY_SEND_ICON"

func noop() {}

// stageIcon copies a real icon into the local OS temp directory. Windows toast
// rendering can reject an otherwise readable WSL UNC path, so the broker gets
// a local path instead. Non-file values remain available as stock icon names.
func stageIcon(icon string) (string, bool, func(), error) {
	if icon == "" {
		return "", false, noop, nil
	}

	info, err := os.Stat(icon) //nolint:gosec // the caller chooses the icon path
	if err != nil {
		return icon, false, noop, nil
	}
	if !info.Mode().IsRegular() {
		return "", false, nil, fmt.Errorf("icon is not a regular file: %s", icon)
	}

	data, err := os.ReadFile(icon) //nolint:gosec // the caller chooses the icon path
	if err != nil {
		return "", false, nil, fmt.Errorf("could not read icon: %w", err)
	}

	temp, err := os.CreateTemp("", "notify-send-*"+filepath.Ext(icon))
	if err != nil {
		return "", false, nil, fmt.Errorf("could not stage icon: %w", err)
	}
	tempPath := temp.Name()
	remove := func() {
		_ = os.Remove(tempPath) //nolint:gosec // path comes from os.CreateTemp
	}

	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		remove()
		return "", false, nil, fmt.Errorf("could not stage icon: %w", err)
	}
	if err := temp.Close(); err != nil {
		remove()
		return "", false, nil, fmt.Errorf("could not stage icon: %w", err)
	}

	return tempPath, true, remove, nil
}

// resolveIcon returns the icon path for a request. An explicit -i/--icon (or
// -n/--app-icon) wins; otherwise the default icon is used. staged reports
// whether cleanup deletes a temporary file.
func resolveIcon(request notificationRequest) (path string, staged bool, cleanup func(), err error) {
	icon := request.Icon
	if icon == "" {
		icon = request.AppIcon
	}
	if icon != "" {
		return stageIcon(icon)
	}

	override := strings.TrimSpace(os.Getenv(iconOverrideEnv))
	switch {
	case strings.EqualFold(override, "none"):
		return "", false, noop, nil
	case override != "":
		if _, err := os.Stat(override); err != nil { //nolint:gosec // the user chooses the override path
			return "", false, nil, fmt.Errorf("could not read %s icon: %w", iconOverrideEnv, err)
		}
		return stageIcon(override)
	}
	path, err = defaultIconPath()
	if err != nil {
		// A missing default icon must not stop the notification.
		return "", false, noop, nil
	}
	return path, false, noop, nil
}

// defaultIconPath writes the embedded icon once to a stable per-user location
// and returns its path. A stable file avoids a race between Windows reading
// the image and a temporary file being deleted.
func defaultIconPath() (string, error) {
	sum := sha256.Sum256(defaultIconPNG)
	name := "icon-" + hex.EncodeToString(sum[:6]) + ".png"

	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "wsl-notify-send")
	path := filepath.Join(dir, name)

	if existing, err := os.ReadFile(path); err == nil && sha256.Sum256(existing) == sum { //nolint:gosec // path is inside the user cache directory
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("could not create icon directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, "icon-*.tmp")
	if err != nil {
		return "", fmt.Errorf("could not write default icon: %w", err)
	}
	tempPath := temp.Name()
	_, writeErr := temp.Write(defaultIconPNG)
	closeErr := temp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("could not write default icon: %w", joinErrors(writeErr, closeErr))
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		// Another process may have written the same file concurrently.
		if _, statErr := os.Stat(path); statErr != nil {
			return "", fmt.Errorf("could not store default icon: %w", err)
		}
	}
	return path, nil
}

func joinErrors(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
