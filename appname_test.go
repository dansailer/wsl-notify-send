package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeOSRelease(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDefaultAppName(t *testing.T) {
	original := osReleasePath
	t.Cleanup(func() { osReleasePath = original })

	ubuntu := writeOSRelease(t, "PRETTY_NAME=\"Ubuntu 24.04.3 LTS\"\nNAME=\"Ubuntu\"\nID=ubuntu\n")
	unquoted := writeOSRelease(t, "NAME=Alpine Linux\n")
	missing := filepath.Join(t.TempDir(), "missing")

	tests := []struct {
		name      string
		distro    string
		osRelease string
		want      string
	}{
		{name: "WSL_DISTRO_NAME wins", distro: "Ubuntu-24.04", osRelease: ubuntu, want: "Ubuntu-24.04"},
		{name: "blank WSL_DISTRO_NAME falls back to os-release", distro: "  ", osRelease: ubuntu, want: "Ubuntu"},
		{name: "unquoted os-release NAME", osRelease: unquoted, want: "Alpine Linux"},
		{name: "fixed fallback", osRelease: missing, want: "WSL"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("WSL_DISTRO_NAME", test.distro)
			osReleasePath = test.osRelease
			if got := defaultAppName(); got != test.want {
				t.Fatalf("defaultAppName() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRunUsesDefaultAppNameOnlyWithoutAppName(t *testing.T) {
	t.Setenv("WSL_DISTRO_NAME", "Debian")

	request := captureSender(t)
	if code := run([]string{"Title"}, &discard{}, &discard{}); code != 0 {
		t.Fatalf("run() exit code = %d", code)
	}
	if request.AppName != "Debian" {
		t.Fatalf("default app name = %q, want Debian", request.AppName)
	}

	for _, args := range [][]string{
		{"-a", "mise", "Title"},
		{"--app-name", "mise", "Title"},
		{"--app-name=mise", "Title"},
	} {
		request := captureSender(t)
		if code := run(args, &discard{}, &discard{}); code != 0 {
			t.Fatalf("run(%q) exit code = %d", args, code)
		}
		if request.AppName != "mise" {
			t.Fatalf("run(%q) app name = %q, want mise", args, request.AppName)
		}
	}
}
