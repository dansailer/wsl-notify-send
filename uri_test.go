package main

import (
	"strings"
	"testing"
)

func TestFocusLaunchURIRoundTrip(t *testing.T) {
	for _, title := range []string{"", "3f5f2596", "opencode · repo [3f5f2596]", `a&b="c" <d> 'e' %41 +`} {
		uri := focusLaunchURI(title)
		if !strings.HasPrefix(uri, "wsl-notify-send://focus") {
			t.Fatalf("uri = %q", uri)
		}
		got, err := parseFocusURI(uri)
		if err != nil || got != title {
			t.Errorf("parseFocusURI(focusLaunchURI(%q)) = %q, %v", title, got, err)
		}
	}
}

func TestParseFocusURI(t *testing.T) {
	valid := map[string]string{
		"wsl-notify-send://focus":                 "",
		"wsl-notify-send://focus/":                "",
		"WSL-NOTIFY-SEND://FOCUS?title=abc":       "abc",
		"wsl-notify-send://focus/?title=a%20b":    "a b",
		"wsl-notify-send://focus?title=%E2%80%A2": "•",
	}
	for uri, want := range valid {
		if got, err := parseFocusURI(uri); err != nil || got != want {
			t.Errorf("parseFocusURI(%q) = %q, %v; want %q", uri, got, err, want)
		}
	}

	invalid := []string{
		"",
		"focus",
		"https://focus?title=x",
		"wsl-notify-send:focus",
		"wsl-notify-send://run",
		"wsl-notify-send://focus:80",
		"wsl-notify-send://user@focus",
		"wsl-notify-send://focus/other",
		"wsl-notify-send://focus#frag",
		"wsl-notify-send://focus?cmd=calc",
		"wsl-notify-send://focus?title=a&title=b",
		"wsl-notify-send://focus?title=a%0Ab",
		"wsl-notify-send://focus?title=a%1B]0;x",
		"wsl-notify-send://focus?title=%FF",
		"wsl-notify-send://focus?title=a;b",
		"wsl-notify-send://focus\n",
		"wsl-notify-send://focus?title=" + strings.Repeat("a", maxMatchTitle+1),
		"wsl-notify-send://focus?title=" + strings.Repeat("a", maxFocusURI),
	}
	for _, uri := range invalid {
		if got, err := parseFocusURI(uri); err == nil {
			t.Errorf("parseFocusURI(%q) = %q, want an error", uri, got)
		}
	}
}

func TestValidateMatchTitle(t *testing.T) {
	if err := validateMatchTitle(strings.Repeat("ä", maxMatchTitle)); err != nil {
		t.Fatalf("title of maximum length: %v", err)
	}
	for _, bad := range []string{"a\x00", "a\tb", "\x1b]0;evil\x07", strings.Repeat("a", maxMatchTitle+1), "\xff"} {
		if validateMatchTitle(bad) == nil {
			t.Errorf("validateMatchTitle(%q) accepted", bad)
		}
	}
}
