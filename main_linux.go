//go:build linux

package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func main() {
	os.Exit(runLinux(os.Args[1:], os.Stdout, os.Stderr))
}

// runLinux is the WSL-side entry point. It handles the OpenCode plugin
// options, answers --help and --version itself, and otherwise converts WSL
// paths and starts the Windows backend notify-send.exe.
func runLinux(args []string, stdout, stderr io.Writer) int {
	if target, action, force, extra := parsePluginCommand(args); action != pluginNone {
		return runPluginCommand(target, action, force, extra, stdout, stderr)
	}
	if isHelpOrVersion(args) {
		return run(args, stdout, stderr)
	}

	backend, err := findBackend()
	if err != nil {
		writef(stderr, "notify-send: %v\n", err)
		return 127
	}

	forwarded := convertIconArgs(args)
	if !hasAppName(args) {
		forwarded = append([]string{"--app-name", defaultAppName()}, forwarded...)
	}
	if override := os.Getenv(iconOverrideEnv); override != "" {
		_ = os.Setenv(iconOverrideEnv, convertIconPath(override))
	}
	_ = os.Setenv("WSLENV", wslenvWith(os.Getenv("WSLENV"), os.LookupEnv))
	if os.Getenv(envDebug) == "1" {
		writef(stderr, "notify-send: invoking Windows backend %s\n", backend)
	}

	cmd := exec.Command(backend, forwarded...) //nolint:gosec // the backend is chosen by the user (env, companion or PATH)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				return 128 + int(status.Signal())
			}
			return exitErr.ExitCode()
		}
		writef(stderr, "notify-send: could not start Windows backend %s: %v\n", backend, err)
		return 126
	}
	return 0
}

// forwardedEnv are the variables notify-send.exe reads. WSL passes a variable
// to Windows processes only when WSLENV lists it.
var forwardedEnv = []string{iconOverrideEnv, envSkipIfFocused, envMatchTitle, envFocusOnClick, envDebug}

// wslenvWith returns current with every set forwardedEnv variable added,
// keeping existing entries (and their flags) unchanged. The one exception is
// WSL_NOTIFY_SEND_ICON: runLinux has already converted it to a Windows path,
// so a path flag such as /p would make WSL convert it a second time.
func wslenvWith(current string, lookup func(string) (string, bool)) string {
	_, iconSet := lookup(iconOverrideEnv)
	listed := map[string]bool{}
	var entries []string
	for _, entry := range strings.Split(current, ":") {
		if entry == "" {
			continue
		}
		name, _, _ := strings.Cut(entry, "/")
		if name == iconOverrideEnv && iconSet {
			entry = name
		}
		listed[name] = true
		entries = append(entries, entry)
	}
	for _, name := range forwardedEnv {
		if _, set := lookup(name); set && !listed[name] {
			entries = append(entries, name)
		}
	}
	return strings.Join(entries, ":")
}

func isHelpOrVersion(args []string) bool {
	opts, _, err := parseOptions(args)
	return err == nil && (opts.help || opts.version) || errors.Is(err, flag.ErrHelp)
}

func findBackend() (string, error) {
	if path := os.Getenv("WSL_NOTIFY_SEND_EXE"); path != "" {
		return path, nil
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		companion := filepath.Join(filepath.Dir(exe), "notify-send.exe")
		if info, err := os.Stat(companion); err == nil && info.Mode().IsRegular() {
			return companion, nil
		}
	}
	if path, err := exec.LookPath("notify-send.exe"); err == nil {
		return path, nil
	}
	return "", errors.New("windows backend notify-send.exe not found; put it next to notify-send or set WSL_NOTIFY_SEND_EXE")
}

// convertIconPath converts an existing WSL path to a Windows path with
// wslpath. Stock icon names and missing files are returned unchanged.
func convertIconPath(path string) string {
	if _, err := os.Stat(path); err != nil { //nolint:gosec // the caller chooses the icon path
		return path
	}
	wslpath, err := exec.LookPath("wslpath")
	if err != nil {
		return path
	}
	out, err := exec.Command(wslpath, "-w", path).Output() //nolint:gosec // wslpath is resolved from PATH and gets the path as one argument
	if err != nil {
		return path
	}
	return strings.TrimRight(string(out), "\r\n")
}

var iconOptions = map[string]bool{
	"--icon": true, "-i": true, "--app-icon": true, "-n": true,
}

// convertIconArgs converts icon paths in all notify-send spellings:
// "--icon PATH", "--icon=PATH", "-i PATH", "-i=PATH" and "-iPATH" (same for
// -n/--app-icon). The separate value of another option, such as
// "--match-title -i", is never treated as an option. Arguments after -- are
// left unchanged.
func convertIconArgs(args []string) []string {
	converted := make([]string, 0, len(args))
	iconValue, otherValue := false, false
	for _, arg := range args {
		switch {
		case iconValue:
			converted = append(converted, convertIconPath(arg))
			iconValue = false
		case otherValue:
			converted = append(converted, arg)
			otherValue = false
		case arg == "--":
			return append(converted, args[len(converted):]...)
		case iconOptions[arg]:
			converted = append(converted, arg)
			iconValue = true
		case valueOptions[arg]:
			converted = append(converted, arg)
			otherValue = true
		default:
			converted = append(converted, convertAttachedIcon(arg))
		}
	}
	return converted
}

func convertAttachedIcon(arg string) string {
	for _, prefix := range []string{"--icon=", "--app-icon="} {
		if value, ok := strings.CutPrefix(arg, prefix); ok {
			return prefix + convertIconPath(value)
		}
	}
	for _, prefix := range []string{"-i", "-n"} {
		if value, ok := strings.CutPrefix(arg, prefix); ok && value != "" {
			value = strings.TrimPrefix(value, "=")
			if strings.HasPrefix(arg[2:], "=") {
				return prefix + "=" + convertIconPath(value)
			}
			return prefix + convertIconPath(value)
		}
	}
	return arg
}

// valueOptions are notify-send options that take a separate value.
var valueOptions = map[string]bool{
	"--icon": true, "-i": true, "--app-icon": true, "-n": true,
	"--urgency": true, "-u": true, "--expire-time": true, "-t": true,
	"--category": true, "-c": true, "--hint": true, "-h": true,
	"--id-fd": true, "--replace-id": true, "-r": true,
	"--action": true, "-A": true, "--selected-action-fd": true, "--activation-token-fd": true,
	"--app-name": true, "-a": true, "--match-title": true,
}

// hasAppName reports whether the caller passed -a/--app-name before --.
func hasAppName(args []string) bool {
	skip := false
	for _, arg := range args {
		if skip {
			skip = false
			continue
		}
		switch {
		case arg == "--":
			return false
		case arg == "--app-name" || arg == "-a" || strings.HasPrefix(arg, "--app-name="):
			return true
		case strings.HasPrefix(arg, "-a") && len(arg) > 2 && !strings.HasPrefix(arg, "--"):
			return true
		case valueOptions[arg]:
			skip = true
		}
	}
	return false
}
