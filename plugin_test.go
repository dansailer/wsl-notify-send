package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func pluginCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	target, action, force, extra := parsePluginCommand(args)
	if action == pluginNone {
		t.Fatalf("parsePluginCommand(%q) found no plugin command", args)
	}
	var stdout, stderr bytes.Buffer
	code := runPluginCommand(target, action, force, extra, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestParsePluginCommand(t *testing.T) {
	tests := []struct {
		args   []string
		action pluginAction
		force  bool
		extra  bool
	}{
		{[]string{"install"}, pluginNone, false, true},
		{[]string{"--force"}, pluginNone, false, false},
		{[]string{"--", "--install-opencode-plugin"}, pluginNone, false, false},
		{[]string{"--install-opencode-plugin"}, pluginInstall, false, false},
		{[]string{"--force", "--install-opencode-plugin"}, pluginInstall, true, false},
		{[]string{"--uninstall-opencode-plugin"}, pluginUninstall, false, false},
		{[]string{"--print-opencode-plugin"}, pluginPrint, false, false},
		{[]string{"--install-opencode-plugin", "Title"}, pluginInstall, false, true},
		{[]string{"--install-opencode-plugin", "--uninstall-opencode-plugin"}, pluginUninstall, false, true},
		{[]string{"--install-opencode-plugin=1"}, pluginNone, false, true},
	}
	for _, tt := range tests {
		_, action, force, extra := parsePluginCommand(tt.args)
		if action != tt.action || force != tt.force || extra != tt.extra {
			t.Errorf("parsePluginCommand(%q) = (%d, %v, %v), want (%d, %v, %v)", tt.args, action, force, extra, tt.action, tt.force, tt.extra)
		}
	}
}

func TestOpencodePluginInstallUninstall(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "opencode", "plugins", "wsl-notify-send.js")

	if code, out, _ := pluginCommand(t, "--print-opencode-plugin"); code != 0 || out != string(opencodePlugin) {
		t.Fatalf("print: code %d, output matches bundled plugin: %v", code, out == string(opencodePlugin))
	}

	if code, _, errOut := pluginCommand(t, "--install-opencode-plugin"); code != 0 {
		t.Fatalf("install: code %d: %s", code, errOut)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, opencodePlugin) {
		t.Fatalf("installed file: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Fatalf("installed mode: %v %v", info.Mode(), err)
	}

	if code, out, _ := pluginCommand(t, "--install-opencode-plugin"); code != 0 || !bytes.Contains([]byte(out), []byte("already installed")) {
		t.Fatalf("second install: code %d, out %q", code, out)
	}

	modified := append([]byte("// changed\n"), opencodePlugin...)
	if err := os.WriteFile(path, modified, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := pluginCommand(t, "--install-opencode-plugin"); code != 1 {
		t.Fatalf("install over modified file: code %d, want 1", code)
	}
	if code, _, _ := pluginCommand(t, "--uninstall-opencode-plugin"); code != 1 {
		t.Fatalf("uninstall modified file: code %d, want 1", code)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, modified) {
		t.Fatal("modified file was changed")
	}

	if code, _, errOut := pluginCommand(t, "--install-opencode-plugin", "--force"); code != 0 {
		t.Fatalf("forced install: code %d: %s", code, errOut)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, opencodePlugin) {
		t.Fatal("forced install did not restore the bundled plugin")
	}

	if code, _, errOut := pluginCommand(t, "--uninstall-opencode-plugin"); code != 0 {
		t.Fatalf("uninstall: code %d: %s", code, errOut)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("plugin still exists: %v", err)
	}
	if code, out, _ := pluginCommand(t, "--uninstall-opencode-plugin"); code != 0 || !bytes.Contains([]byte(out), []byte("not installed")) {
		t.Fatalf("second uninstall: code %d, out %q", code, out)
	}
}

func TestOpencodePluginPathFallsBackToHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows home directory
	t.Setenv("XDG_CONFIG_HOME", "relative/ignored")
	got, err := opencodeV2.path()
	want := filepath.Join(home, ".config", "opencode", "plugins", "wsl-notify-send.js")
	if err != nil || got != want {
		t.Fatalf("opencodeV2.path() = %q, %v; want %q", got, err, want)
	}
}

func TestPluginCommandRejectsInvalidCombinations(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{
		{"--install-opencode-plugin", "Title"},
		{"--print-opencode-plugin", "--force"},
		{"--uninstall-opencode-plugin", "--force"},
	} {
		if code, _, _ := pluginCommand(t, args...); code != 2 {
			t.Errorf("%q: code %d, want 2", args, code)
		}
	}
	if code, _, errOut := pluginCommand(t, "--install-opencode-plugin", "--install-opencode-v1-plugin"); code != 2 || !strings.Contains(errOut, "--print-opencode-v1-plugin") || !strings.Contains(errOut, "--print-opencode-plugin") {
		t.Fatalf("mixed plugin versions: code %d, stderr %q, want both option sets", code, errOut)
	}
}

func TestParseOpencodeV1PluginCommand(t *testing.T) {
	tests := []struct {
		args   []string
		v1     bool
		action pluginAction
		force  bool
		extra  bool
	}{
		{[]string{"--install-opencode-v1-plugin"}, true, pluginInstall, false, false},
		{[]string{"--force", "--install-opencode-v1-plugin"}, true, pluginInstall, true, false},
		{[]string{"--uninstall-opencode-v1-plugin"}, true, pluginUninstall, false, false},
		{[]string{"--print-opencode-v1-plugin"}, true, pluginPrint, false, false},
		{[]string{"--install-opencode-plugin"}, false, pluginInstall, false, false},
		{[]string{"--install-opencode-plugin", "--v1"}, false, pluginInstall, false, true},
		{[]string{"--install-opencode-v1-plugin", "--uninstall-opencode-plugin"}, false, pluginUninstall, false, true},
		{[]string{"--install-opencode-v1-plugin", "--uninstall-opencode-v1-plugin"}, true, pluginUninstall, false, true},
		{[]string{"--", "--install-opencode-v1-plugin"}, false, pluginNone, false, false},
		{[]string{"install-opencode-v1-plugin"}, false, pluginNone, false, true},
	}
	for _, tt := range tests {
		target, action, force, extra := parsePluginCommand(tt.args)
		if (target.suffix == "-v1") != tt.v1 || action != tt.action || force != tt.force || extra != tt.extra {
			t.Errorf("parsePluginCommand(%q) = (v1=%v, %d, %v, %v), want (v1=%v, %d, %v, %v)", tt.args, target.suffix == "-v1", action, force, extra, tt.v1, tt.action, tt.force, tt.extra)
		}
	}
}

func TestOpencodeV1PluginInstallUninstall(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "opencode", "plugin", "wsl-notify-send.js")
	v2Path := filepath.Join(config, "opencode", "plugins", "wsl-notify-send.js")

	if code, out, _ := pluginCommand(t, "--print-opencode-v1-plugin"); code != 0 || out != string(opencodeV1Plugin) {
		t.Fatalf("print: code %d, output matches bundled v1 plugin: %v", code, out == string(opencodeV1Plugin))
	}
	if bytes.Equal(opencodeV1Plugin, opencodePlugin) || !bytes.Contains(opencodeV1Plugin, []byte("export const WslNotifySend")) || bytes.Contains(opencodeV1Plugin, []byte("export default")) {
		t.Fatal("embedded v1 plugin is not the v1 plugin")
	}

	if code, out, errOut := pluginCommand(t, "--install-opencode-v1-plugin"); code != 0 || !strings.Contains(out, "Installed OpenCode v1 plugin: "+path) {
		t.Fatalf("install: code %d, out %q: %s", code, out, errOut)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, opencodeV1Plugin) {
		t.Fatalf("installed file: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Fatalf("installed mode: %v %v", info.Mode(), err)
	}
	if _, err := os.Stat(v2Path); !os.IsNotExist(err) {
		t.Fatalf("v1 install touched the V2 plugin path: %v", err)
	}

	if code, out, _ := pluginCommand(t, "--install-opencode-v1-plugin"); code != 0 || !strings.Contains(out, "already installed") {
		t.Fatalf("second install: code %d, out %q", code, out)
	}

	modified := append([]byte("// changed\n"), opencodeV1Plugin...)
	if err := os.WriteFile(path, modified, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := pluginCommand(t, "--install-opencode-v1-plugin"); code != 1 {
		t.Fatalf("install over modified file: code %d, want 1", code)
	}
	if code, _, _ := pluginCommand(t, "--uninstall-opencode-v1-plugin"); code != 1 {
		t.Fatalf("uninstall modified file: code %d, want 1", code)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, modified) {
		t.Fatal("modified file was changed")
	}

	if code, _, errOut := pluginCommand(t, "--install-opencode-v1-plugin", "--force"); code != 0 {
		t.Fatalf("forced install: code %d: %s", code, errOut)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, opencodeV1Plugin) {
		t.Fatal("forced install did not restore the bundled v1 plugin")
	}

	// Installing the V2 plugin leaves the v1 plugin alone.
	if code, out, errOut := pluginCommand(t, "--install-opencode-plugin"); code != 0 || !strings.Contains(out, "Warning: OpenCode v1 plugin is also installed at "+path) {
		t.Fatalf("V2 install: code %d: %s", code, errOut)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, opencodeV1Plugin) {
		t.Fatal("V2 install changed the v1 plugin")
	}

	if code, out, errOut := pluginCommand(t, "--uninstall-opencode-v1-plugin"); code != 0 || !strings.Contains(out, "Removed OpenCode v1 plugin") {
		t.Fatalf("uninstall: code %d, out %q: %s", code, out, errOut)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("v1 plugin still exists: %v", err)
	}
	if code, out, _ := pluginCommand(t, "--uninstall-opencode-v1-plugin"); code != 0 || !strings.Contains(out, "not installed") {
		t.Fatalf("second uninstall: code %d, out %q", code, out)
	}
}

func TestOpencodeV1PluginPathFallsBackToHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	got, err := opencodeV1.path()
	want := filepath.Join(home, ".config", "opencode", "plugin", "wsl-notify-send.js")
	if err != nil || got != want {
		t.Fatalf("opencodeV1.path() = %q, %v; want %q", got, err, want)
	}
}

func TestOpencodeV1PluginRejectsInvalidCombinations(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--install-opencode-v1-plugin", "Title"}, "--install-opencode-v1-plugin"},
		{[]string{"--print-opencode-v1-plugin", "--force"}, "--force cannot be combined with --print-opencode-v1-plugin"},
		{[]string{"--uninstall-opencode-v1-plugin", "--force"}, "--force only applies to --install-opencode-v1-plugin"},
		{[]string{"--install-opencode-v1-plugin", "--install-opencode-plugin"}, "must be used alone"},
	} {
		if code, _, errOut := pluginCommand(t, tt.args...); code != 2 || !strings.Contains(errOut, tt.want) {
			t.Errorf("%q: code %d, stderr %q, want 2 and %q", tt.args, code, errOut, tt.want)
		}
	}
}

func TestPluginInstallWarnsOnlyForOtherBundledPlugin(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	v1Path := filepath.Join(config, "opencode", "plugin", opencodePluginFile)
	v2Path := filepath.Join(config, "opencode", "plugins", opencodePluginFile)
	if err := os.MkdirAll(filepath.Dir(v2Path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(v2Path, opencodePlugin, 0o600); err != nil {
		t.Fatal(err)
	}

	if code, out, errOut := pluginCommand(t, "--install-opencode-v1-plugin"); code != 0 || !strings.Contains(out, "Warning: OpenCode plugin is also installed at "+v2Path) {
		t.Fatalf("install with bundled V2 plugin: code %d, out %q, stderr %q", code, out, errOut)
	}

	if err := os.WriteFile(v2Path, []byte("custom plugin"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := pluginCommand(t, "--install-opencode-v1-plugin"); code != 0 || strings.Contains(out, "Warning:") {
		t.Fatalf("install with custom V2 plugin: code %d, out %q, stderr %q", code, out, errOut)
	}
	if _, err := os.Stat(v1Path); err != nil {
		t.Fatalf("v1 plugin was not installed: %v", err)
	}
}

func TestUsageListsBothPluginOptionSets(t *testing.T) {
	var stdout bytes.Buffer
	printUsage(&stdout)
	for _, option := range []string{
		"--install-opencode-plugin", "--uninstall-opencode-plugin", "--print-opencode-plugin",
		"--install-opencode-v1-plugin", "--uninstall-opencode-v1-plugin", "--print-opencode-v1-plugin",
	} {
		if !strings.Contains(stdout.String(), option) {
			t.Errorf("usage misses %s", option)
		}
	}
}

func TestPluginInstallPrintsWindowsTerminalTip(t *testing.T) {
	const tip = "Terminal Emulation > Suppress title changes to Off"
	for _, option := range []string{"--install-opencode-plugin", "--install-opencode-v1-plugin"} {
		t.Run(option, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			code, out, errOut := pluginCommand(t, option)
			if code != 0 || !strings.Contains(out, tip) {
				t.Fatalf("install: code %d, stdout %q, stderr %q; want Windows Terminal profile tip", code, out, errOut)
			}
		})
	}
}

func TestExpandShortFlags(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"-ep", "-e -p"},
		{"-pew", "-p -e -w"},
		{"-ucritical", "-ucritical"},
		{"-xp", "-xp"},
		{"--ep", "--ep"},
		{"-e", "-e"},
	}
	for _, tt := range tests {
		got := expandShortFlags([]string{tt.in, "Title"})
		if joined := joinArgs(got); joined != tt.want+" Title" {
			t.Errorf("expandShortFlags(%q) = %q, want %q", tt.in, joined, tt.want+" Title")
		}
	}
	if got := joinArgs(expandShortFlags([]string{"--", "-ep"})); got != "-- -ep" {
		t.Errorf("after --: %q", got)
	}
}

func joinArgs(args []string) string {
	out := ""
	for i, a := range args {
		if i > 0 {
			out += " "
		}
		out += a
	}
	return out
}
