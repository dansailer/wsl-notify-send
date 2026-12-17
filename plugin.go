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

// The OpenCode plugins installed by the plugin options. The .js files are the
// single source of truth.
var (
	//go:embed opencode-plugin.js
	opencodePlugin []byte
	//go:embed opencode-plugin-v1.js
	opencodeV1Plugin []byte
)

const opencodePluginFile = "wsl-notify-send.js"

// opencodePluginTarget describes one bundled plugin: how it is named in
// messages, its option suffix and the directory OpenCode loads it from.
type opencodePluginTarget struct {
	label   string // "OpenCode" (V2) or "OpenCode v1"
	suffix  string // "" (V2) or "-v1"
	dir     string // "plugins" (V2) or "plugin" (v1; V2 and v1 also load "plugins")
	content []byte
}

func (t opencodePluginTarget) option(verb string) string {
	return "--" + verb + "-opencode" + t.suffix + "-plugin"
}

var (
	opencodeV2 = opencodePluginTarget{label: "OpenCode", dir: "plugins", content: opencodePlugin}
	opencodeV1 = opencodePluginTarget{label: "OpenCode v1", suffix: "-v1", dir: "plugin", content: opencodeV1Plugin}
)

type pluginAction int

const (
	pluginNone pluginAction = iota
	pluginInstall
	pluginUninstall
	pluginPrint
)

// parsePluginCommand looks for the long-only plugin options before --.
// It returns the plugin they refer to (OpenCode V2 by default), the action,
// whether --force was given, and whether any other argument was present.
func parsePluginCommand(args []string) (target opencodePluginTarget, action pluginAction, force, extra bool) {
	target = opencodeV2
	for _, arg := range args {
		if arg == "--" {
			break
		}
		var (
			found  pluginAction
			chosen = opencodeV2
		)
		switch arg {
		case "--install-opencode-plugin":
			found = pluginInstall
		case "--uninstall-opencode-plugin":
			found = pluginUninstall
		case "--print-opencode-plugin":
			found = pluginPrint
		case "--install-opencode-v1-plugin":
			found, chosen = pluginInstall, opencodeV1
		case "--uninstall-opencode-v1-plugin":
			found, chosen = pluginUninstall, opencodeV1
		case "--print-opencode-v1-plugin":
			found, chosen = pluginPrint, opencodeV1
		case "--force":
			force = true
			continue
		default:
			extra = true
			continue
		}
		if action != pluginNone && (action != found || target.suffix != chosen.suffix) {
			extra = true
		}
		action, target = found, chosen
	}
	if action == pluginNone && force {
		// --force alone is not a plugin command; let normal parsing reject it.
		return opencodeV2, pluginNone, false, false
	}
	return target, action, force, extra
}

// path returns the plugin file path:
// $XDG_CONFIG_HOME/opencode/<dir>/wsl-notify-send.js, otherwise
// ~/.config/opencode/<dir>/wsl-notify-send.js.
func (t opencodePluginTarget) path() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" && filepath.IsAbs(dir) {
		return filepath.Join(dir, "opencode", t.dir, opencodePluginFile), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not find the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "opencode", t.dir, opencodePluginFile), nil
}

// runPluginCommand handles the plugin options on the Linux/WSL side, where
// OpenCode runs. It never shows a toast.
func runPluginCommand(target opencodePluginTarget, action pluginAction, force, extra bool, stdout, stderr io.Writer) int {
	if extra {
		writeLine(stderr, "notify-send: OpenCode plugin options (--install-opencode-plugin, --uninstall-opencode-plugin, --print-opencode-plugin, --install-opencode-v1-plugin, --uninstall-opencode-v1-plugin and --print-opencode-v1-plugin) must be used alone (only --force may be combined)")
		return 2
	}
	if action == pluginPrint {
		if force {
			writeLine(stderr, "notify-send: --force cannot be combined with "+target.option("print"))
			return 2
		}
		_, _ = stdout.Write(target.content)
		return 0
	}
	if action == pluginUninstall && force {
		writeLine(stderr, "notify-send: --force only applies to "+target.option("install"))
		return 2
	}

	path, err := target.path()
	if err == nil {
		if action == pluginInstall {
			err = installOpencodePlugin(target, path, force, stdout)
		} else {
			err = uninstallOpencodePlugin(target, path, stdout)
		}
	}
	if err != nil {
		writef(stderr, "notify-send: %v\n", err)
		return 1
	}
	return 0
}

func installOpencodePlugin(target opencodePluginTarget, path string, force bool, stdout io.Writer) error {
	warnIfOtherPluginInstalled(target, stdout)
	existing, err := os.ReadFile(path) //nolint:gosec // path is the OpenCode plugin path in the user config directory
	switch {
	case err == nil && bytes.Equal(existing, target.content):
		writef(stdout, "%s plugin already installed: %s\n", target.label, path)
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
	_, writeErr := temp.Write(target.content)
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
	writef(stdout, "Installed %s plugin: %s\n", target.label, path)
	writeLine(stdout, "Restart OpenCode to load it.")
	writeLine(stdout, `For best results in Windows Terminal, set your WSL profile's Terminal Emulation > Suppress title changes to Off.`)
	return nil
}

// warnIfOtherPluginInstalled avoids silently loading both bundled plugins in
// OpenCode versions that scan both plugin directories.
func warnIfOtherPluginInstalled(target opencodePluginTarget, stdout io.Writer) {
	other := opencodeV2
	if target.suffix == opencodeV2.suffix {
		other = opencodeV1
	}
	path, err := other.path()
	if err != nil {
		return
	}
	content, err := os.ReadFile(path) //nolint:gosec // path is the OpenCode plugin path in the user config directory
	if err == nil && bytes.Equal(content, other.content) {
		writef(stdout, "Warning: %s plugin is also installed at %s; OpenCode may load both plugins. Uninstall one version to avoid duplicate toasts or plugin load errors.\n", other.label, path)
	}
}

// uninstallOpencodePlugin removes the plugin file only if it is the bundled
// plugin, so a user's own file with the same name is never deleted.
func uninstallOpencodePlugin(target opencodePluginTarget, path string, stdout io.Writer) error {
	existing, err := os.ReadFile(path) //nolint:gosec // path is the OpenCode plugin path in the user config directory
	if errors.Is(err, os.ErrNotExist) {
		writef(stdout, "%s plugin is not installed: %s\n", target.label, path)
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not read %s: %w", path, err)
	}
	if !bytes.Equal(existing, target.content) {
		return fmt.Errorf("%s differs from the bundled plugin; remove it manually if you want it gone", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("could not remove %s: %w", path, err)
	}
	writef(stdout, "Removed %s plugin: %s\n", target.label, path)
	return nil
}
