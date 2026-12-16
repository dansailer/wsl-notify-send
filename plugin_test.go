package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func pluginCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	action, force, extra := parsePluginCommand(args)
	if action == pluginNone {
		t.Fatalf("parsePluginCommand(%q) found no plugin command", args)
	}
	var stdout, stderr bytes.Buffer
	code := runPluginCommand(action, force, extra, &stdout, &stderr)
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
		action, force, extra := parsePluginCommand(tt.args)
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
	got, err := opencodePluginPath()
	want := filepath.Join(home, ".config", "opencode", "plugins", "wsl-notify-send.js")
	if err != nil || got != want {
		t.Fatalf("opencodePluginPath() = %q, %v; want %q", got, err, want)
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
