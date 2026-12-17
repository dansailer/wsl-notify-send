package main

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

const windowsTerminalExe = `C:\Program Files\WindowsApps\Microsoft.WindowsTerminal\WindowsTerminal.exe`

func clearTerminalEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{envSkipIfFocused, envMatchTitle, envFocusOnClick, envDebug} {
		t.Setenv(name, "")
	}
}

func TestTerminalOptionsAreOptIn(t *testing.T) {
	clearTerminalEnv(t)
	opts, _, err := parseOptions([]string{"Title"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.SkipIfFocused || opts.FocusOnClick || opts.MatchTitle != "" {
		t.Fatalf("defaults = %+v", opts.notificationRequest)
	}
}

func TestTerminalOptionsFromFlags(t *testing.T) {
	clearTerminalEnv(t)
	opts, positional, err := parseOptions([]string{"--skip-if-focused", "--match-title", "3f5f2596", "--focus-on-click", "Title"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.SkipIfFocused || !opts.FocusOnClick || opts.MatchTitle != "3f5f2596" || len(positional) != 1 {
		t.Fatalf("options = %+v, positional %q", opts.notificationRequest, positional)
	}
	opts, _, err = parseOptions([]string{"--match-title=[abc]", "Title"})
	if err != nil || opts.MatchTitle != "[abc]" {
		t.Fatalf("--match-title= form: %q, %v", opts.MatchTitle, err)
	}
}

func TestTerminalOptionsFromEnvironment(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv(envSkipIfFocused, "1")
	t.Setenv(envMatchTitle, "  3f5f2596 ")
	t.Setenv(envFocusOnClick, "true")
	opts, _, err := parseOptions([]string{"Title"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.SkipIfFocused || !opts.FocusOnClick || opts.MatchTitle != "3f5f2596" {
		t.Fatalf("options = %+v", opts.notificationRequest)
	}

	// Command-line options win over the environment.
	opts, _, err = parseOptions([]string{"--skip-if-focused=false", "--focus-on-click=false", "--match-title", "other", "Title"})
	if err != nil || opts.SkipIfFocused || opts.FocusOnClick || opts.MatchTitle != "other" {
		t.Fatalf("flags over env = %+v, %v", opts.notificationRequest, err)
	}

	for _, value := range []string{"0", "false", "no", "garbage", ""} {
		t.Setenv(envSkipIfFocused, value)
		if envEnabled(envSkipIfFocused) {
			t.Errorf("envEnabled with %q = true", value)
		}
	}
}

func TestTerminalOptionsRejectInvalidMatchTitle(t *testing.T) {
	clearTerminalEnv(t)
	var stderr bytes.Buffer
	if code := run([]string{"--match-title", "a\x1b]0;x", "Title"}, &bytes.Buffer{}, &stderr); code != 2 {
		t.Fatalf("code %d, stderr %q", code, stderr.String())
	}
	// An invalid environment value is ignored (with a debug warning), so it
	// cannot break every notification.
	t.Setenv(envMatchTitle, strings.Repeat("a", maxMatchTitle+1))
	opts, _, err := parseOptions([]string{"Title"})
	if err != nil || opts.MatchTitle != "" || len(opts.warnings) != 1 {
		t.Fatalf("overlong env title: %+v, warnings %q, %v", opts.notificationRequest, opts.warnings, err)
	}
	captureSender(t)
	stderr.Reset()
	t.Setenv(envDebug, "1")
	if code := run([]string{"Title"}, &bytes.Buffer{}, &stderr); code != 0 || !strings.Contains(stderr.String(), "ignoring "+envMatchTitle) {
		t.Fatalf("code %d, stderr %q", code, stderr.String())
	}
}

func TestRunSkipIfFocused(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		fg       foregroundWindow
		fgKnown  bool
		wantSent bool
	}{
		{"terminal focused", []string{"--skip-if-focused"}, foregroundWindow{windowsTerminalExe, "bash"}, true, false},
		{"matching tab focused", []string{"--skip-if-focused", "--match-title", "3f5f2596"}, foregroundWindow{windowsTerminalExe, "opencode [3f5f2596]"}, true, false},
		{"other tab focused", []string{"--skip-if-focused", "--match-title", "3f5f2596"}, foregroundWindow{windowsTerminalExe, "htop"}, true, true},
		{"another terminal focused", []string{"--skip-if-focused"}, foregroundWindow{`C:\WezTerm\wezterm-gui.exe`, "bash"}, true, true},
		{"browser focused", []string{"--skip-if-focused", "--match-title", "3f5f2596"}, foregroundWindow{`C:\Firefox\firefox.exe`, "[3f5f2596]"}, true, true},
		{"no foreground window (locked, headless or not Windows)", []string{"--skip-if-focused"}, foregroundWindow{}, false, true},
		{"option not given", nil, foregroundWindow{windowsTerminalExe, "bash"}, true, true},
		{"match title alone does not suppress", []string{"--match-title", "bash"}, foregroundWindow{windowsTerminalExe, "bash"}, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearTerminalEnv(t)
			sent := false
			original := sendNotification
			t.Cleanup(func() { sendNotification = original })
			sendNotification = func(notificationRequest) error { sent = true; return nil }
			setForeground(t, tt.fg, tt.fgKnown)

			var stdout, stderr bytes.Buffer
			code := run(append(append([]string{}, tt.args...), "--print-id", "Title"), &stdout, &stderr)
			if code != 0 || sent != tt.wantSent {
				t.Fatalf("code %d, sent %v (want %v), stderr %q", code, sent, tt.wantSent, stderr.String())
			}
			// Callers that read the ID get one either way.
			if _, err := strconv.Atoi(strings.TrimSpace(stdout.String())); err != nil {
				t.Fatalf("notification ID = %q", stdout.String())
			}
		})
	}
}

func TestRunSkipIfFocusedDebugOutput(t *testing.T) {
	clearTerminalEnv(t)
	captureSender(t)
	setForeground(t, foregroundWindow{windowsTerminalExe, "opencode [3f5f2596]"}, true)

	var stderr bytes.Buffer
	if code := run([]string{"--skip-if-focused", "Title"}, &bytes.Buffer{}, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("without debug: code %d, stderr %q", code, stderr.String())
	}
	t.Setenv(envDebug, "1")
	if code := run([]string{"--skip-if-focused", "Title"}, &bytes.Buffer{}, &stderr); code != 0 || !strings.Contains(stderr.String(), "toast suppressed") {
		t.Fatalf("with debug: code %d, stderr %q", code, stderr.String())
	}
}

func TestRunPassesTerminalOptionsToSender(t *testing.T) {
	clearTerminalEnv(t)
	request := captureSender(t)
	if code := run([]string{"--focus-on-click", "--match-title", "3f5f2596", "Title"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 0 {
		t.Fatalf("code %d", code)
	}
	if !request.FocusOnClick || request.MatchTitle != "3f5f2596" {
		t.Fatalf("request = %+v", request)
	}
}

func TestUsageListsTerminalOptions(t *testing.T) {
	var stdout bytes.Buffer
	printUsage(&stdout)
	for _, want := range []string{"--skip-if-focused", "--match-title", "--focus-on-click"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("usage misses %s", want)
		}
	}
}
