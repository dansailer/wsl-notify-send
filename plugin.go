package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// opencodePlugin is the OpenCode plugin installed by --install-opencode-plugin.
// opencode-plugin.js is the single source of truth.
//
//go:embed opencode-plugin.js
var opencodePlugin []byte

const opencodePluginFile = "wsl-notify-send.js"

type pluginAction int

const (
	pluginNone pluginAction = iota
	pluginInstall
	pluginUninstall
	pluginPrint
)

// parsePluginCommand looks for the long-only plugin options before --.
// It returns the action, whether --force was given, and whether any other
// argument was present.
func parsePluginCommand(args []string) (action pluginAction, force, extra bool) {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		switch arg {
		case "--install-opencode-plugin":
			if action != pluginNone && action != pluginInstall {
				extra = true
			}
			action = pluginInstall
		case "--uninstall-opencode-plugin":
			if action != pluginNone && action != pluginUninstall {
				extra = true
			}
			action = pluginUninstall
		case "--print-opencode-plugin":
			if action != pluginNone && action != pluginPrint {
				extra = true
			}
			action = pluginPrint
		case "--force":
			force = true
		default:
			extra = true
		}
	}
	if action == pluginNone && force {
		// --force alone is not a plugin command; let normal parsing reject it.
		return pluginNone, false, false
	}
	return action, force, extra
}

// opencodePluginPath returns the plugin file path:
// $XDG_CONFIG_HOME/opencode/plugins/wsl-notify-send.js, otherwise
// ~/.config/opencode/plugins/wsl-notify-send.js.
func opencodePluginPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" && filepath.IsAbs(dir) {
		return filepath.Join(dir, "opencode", "plugins", opencodePluginFile), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not find the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "opencode", "plugins", opencodePluginFile), nil
}

// runPluginCommand handles the plugin options on the Linux/WSL side, where
// OpenCode runs. It never shows a toast.
func runPluginCommand(action pluginAction, force, extra bool, stdout, stderr io.Writer) int {
	if extra {
		writeLine(stderr, "notify-send: --install-opencode-plugin, --uninstall-opencode-plugin and --print-opencode-plugin must be used alone (only --force may be combined)")
		return 2
	}
	if action == pluginPrint {
		if force {
			writeLine(stderr, "notify-send: --force cannot be combined with --print-opencode-plugin")
			return 2
		}
		_, _ = stdout.Write(opencodePlugin)
		return 0
	}
	if action == pluginUninstall && force {
		writeLine(stderr, "notify-send: --force only applies to --install-opencode-plugin")
		return 2
	}

	path, err := opencodePluginPath()
	if err == nil {
		if action == pluginInstall {
			err = installOpencodePlugin(path, force, stdout)
		} else {
			err = uninstallOpencodePlugin(path, stdout)
		}
	}
	if err != nil {
		writef(stderr, "notify-send: %v\n", err)
		return 1
	}
	return 0
}

func installOpencodePlugin(path string, force bool, stdout io.Writer) error {
	existing, err := os.ReadFile(path) //nolint:gosec // path is the OpenCode plugin path in the user config directory
	switch {
	case err == nil && bytes.Equal(existing, opencodePlugin):
		writef(stdout, "OpenCode plugin already installed: %s\n", path)
		return nil
	case err == nil && !force:
		return fmt.Errorf("%s exists and differs from the bundled plugin; rerun with --force to overwrite it", path)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("could not read %s: %w", path, err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("could not create plugin directory: %w", err)
	}
	// Write a temporary file and rename it, so OpenCode never reads a partial file.
	temp, err := os.CreateTemp(filepath.Dir(path), ".wsl-notify-send-*.tmp")
	if err != nil {
		return fmt.Errorf("could not write plugin: %w", err)
	}
	tempPath := temp.Name()
	_, writeErr := temp.Write(opencodePlugin)
	chmodErr := temp.Chmod(0o644)
	closeErr := temp.Close()
	if err := errors.Join(writeErr, chmodErr, closeErr); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("could not write plugin: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("could not install plugin: %w", err)
	}
	writef(stdout, "Installed OpenCode plugin: %s\n", path)
	writeLine(stdout, "Restart OpenCode to load it.")
	return nil
}

// uninstallOpencodePlugin removes the plugin file only if it is the bundled
// plugin, so a user's own file with the same name is never deleted.
func uninstallOpencodePlugin(path string, stdout io.Writer) error {
	existing, err := os.ReadFile(path) //nolint:gosec // path is the OpenCode plugin path in the user config directory
	if errors.Is(err, os.ErrNotExist) {
		writef(stdout, "OpenCode plugin is not installed: %s\n", path)
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not read %s: %w", path, err)
	}
	if !bytes.Equal(existing, opencodePlugin) {
		return fmt.Errorf("%s differs from the bundled plugin; remove it manually if you want it gone", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("could not remove %s: %w", path, err)
	}
	writef(stdout, "Removed OpenCode plugin: %s\n", path)
	return nil
}
