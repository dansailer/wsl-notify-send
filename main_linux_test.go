//go:build linux

package main

import (
	"slices"
	"testing"
)

func TestWSLENVForwardsSetVariables(t *testing.T) {
	env := map[string]string{envSkipIfFocused: "1", envMatchTitle: "x", iconOverrideEnv: "none"}
	lookup := func(name string) (string, bool) { v, ok := env[name]; return v, ok }

	if got, want := wslenvWith("", lookup), "WSL_NOTIFY_SEND_ICON:WSL_NOTIFY_SEND_SKIP_IF_FOCUSED:WSL_NOTIFY_SEND_MATCH_TITLE"; got != want {
		t.Fatalf("wslenvWith(\"\") = %q, want %q", got, want)
	}
	// Existing entries and their flags are kept, and nothing is listed twice.
	if got, want := wslenvWith("USERPROFILE/p:WSL_NOTIFY_SEND_MATCH_TITLE/u", lookup),
		"USERPROFILE/p:WSL_NOTIFY_SEND_MATCH_TITLE/u:WSL_NOTIFY_SEND_ICON:WSL_NOTIFY_SEND_SKIP_IF_FOCUSED"; got != want {
		t.Fatalf("wslenvWith(existing) = %q, want %q", got, want)
	}
	none := func(string) (string, bool) { return "", false }
	if got := wslenvWith("A:B", none); got != "A:B" {
		t.Fatalf("nothing set: %q", got)
	}
	// The icon is already a Windows path, so its translation flags go.
	if got, want := wslenvWith("WSL_NOTIFY_SEND_ICON/p:A", lookup), "WSL_NOTIFY_SEND_ICON:A:WSL_NOTIFY_SEND_SKIP_IF_FOCUSED:WSL_NOTIFY_SEND_MATCH_TITLE"; got != want {
		t.Fatalf("icon with /p = %q, want %q", got, want)
	}
	if got := wslenvWith("WSL_NOTIFY_SEND_ICON/p", none); got != "WSL_NOTIFY_SEND_ICON/p" {
		t.Fatalf("unset icon entry changed: %q", got)
	}
}

func TestOptionValuesAreNotOptions(t *testing.T) {
	// The value of --match-title is never an icon option or an app name.
	got := convertIconArgs([]string{"--match-title", "-i", "Title"})
	if !slices.Equal(got, []string{"--match-title", "-i", "Title"}) {
		t.Fatalf("convertIconArgs = %q", got)
	}
	if hasAppName([]string{"--match-title", "-a", "Title"}) {
		t.Fatal("--match-title value was taken as an app name")
	}
	if !hasAppName([]string{"--match-title", "x", "-a", "app", "Title"}) {
		t.Fatal("app name after --match-title was missed")
	}
	// Plain flags pass through unchanged.
	args := []string{"--skip-if-focused", "--focus-on-click", "--match-title=x", "--", "-i"}
	if got := convertIconArgs(args); !slices.Equal(got, args) {
		t.Fatalf("convertIconArgs = %q", got)
	}
}
