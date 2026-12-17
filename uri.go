package main

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The toast click handler is a per-user URL protocol: clicking a toast opens
// wsl-notify-send://focus or wsl-notify-send://focus?title=<match title>.
// Any program can open such a URI, so the handler accepts only that shape and
// only ever focuses Windows Terminal.
const (
	focusScheme   = "wsl-notify-send"
	focusAction   = "focus"
	maxFocusURI   = 2048
	maxMatchTitle = 256
)

// focusLaunchURI returns the toast launch URI for a match title.
func focusLaunchURI(title string) string {
	uri := focusScheme + "://" + focusAction
	if title != "" {
		uri += "?" + url.Values{"title": {title}}.Encode()
	}
	return uri
}

// parseFocusURI validates a click URI and returns its optional title.
func parseFocusURI(raw string) (string, error) {
	if len(raw) > maxFocusURI {
		return "", errors.New("focus URI is too long")
	}
	if hasControl(raw) {
		return "", errors.New("focus URI contains control characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid focus URI: %w", err)
	}
	if u.Scheme != focusScheme || !strings.EqualFold(u.Host, focusAction) || (u.Path != "" && u.Path != "/") ||
		u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return "", fmt.Errorf("unsupported focus URI %q", raw)
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", fmt.Errorf("invalid focus URI query: %w", err)
	}
	for key, values := range query {
		if key != "title" || len(values) != 1 {
			return "", fmt.Errorf("unsupported focus URI parameter %q", key)
		}
	}
	title := query.Get("title")
	if err := validateMatchTitle(title); err != nil {
		return "", err
	}
	return title, nil
}

// validateMatchTitle checks a --match-title value or a click URI title.
func validateMatchTitle(title string) error {
	switch {
	case !utf8.ValidString(title):
		return errors.New("match title is not valid UTF-8")
	case hasControl(title):
		return errors.New("match title contains control characters")
	case utf8.RuneCountInString(title) > maxMatchTitle:
		return fmt.Errorf("match title is longer than %d characters", maxMatchTitle)
	}
	return nil
}

func hasControl(value string) bool {
	return strings.ContainsFunc(value, unicode.IsControl)
}
