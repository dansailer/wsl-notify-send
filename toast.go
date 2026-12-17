package main

import (
	"encoding/xml"
	"strings"
	"unicode/utf8"
)

// maxToastText is the longest title or body sent to Windows. Toasts show only
// a few lines, and Windows limits the size of a process environment block,
// which carries the payload to PowerShell.
const maxToastText = 1024

// toast is the content of one Windows toast.
type toast struct {
	Title  string
	Body   string
	Icon   string // image path or URI; empty for none
	Launch string // protocol URI opened when the toast is clicked; empty for none
	Long   bool   // long display duration
	Silent bool   // no sound
}

// xml builds the Windows toast payload (ToastGeneric template). Text and
// attributes are escaped by encoding/xml; characters that XML 1.0 cannot
// represent are dropped.
func (t toast) xml() string {
	var b strings.Builder
	b.WriteString(`<toast duration="`)
	if t.Long {
		b.WriteString("long")
	} else {
		b.WriteString("short")
	}
	b.WriteString(`"`)
	if t.Launch != "" {
		b.WriteString(` activationType="protocol" launch="`)
		b.WriteString(escapeXML(t.Launch))
		b.WriteString(`"`)
	}
	b.WriteString(`><visual><binding template="ToastGeneric">`)
	if t.Icon != "" {
		b.WriteString(`<image placement="appLogoOverride" src="`)
		b.WriteString(escapeXML(t.Icon))
		b.WriteString(`"/>`)
	}
	b.WriteString("<text>")
	b.WriteString(escapeXML(truncateText(t.Title)))
	b.WriteString("</text>")
	if body := truncateText(t.Body); body != "" {
		b.WriteString("<text>")
		b.WriteString(escapeXML(body))
		b.WriteString("</text>")
	}
	b.WriteString("</binding></visual>")
	if t.Silent {
		b.WriteString(`<audio silent="true"/>`)
	} else {
		b.WriteString(`<audio src="ms-winsoundevent:Notification.Default"/>`)
	}
	b.WriteString("</toast>")
	return b.String()
}

func truncateText(value string) string {
	if utf8.RuneCountInString(value) <= maxToastText {
		return value
	}
	runes := []rune(value)
	return string(runes[:maxToastText-1]) + "…"
}

func escapeXML(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(stripInvalidXML(value)))
	return b.String()
}

// stripInvalidXML removes control characters that are not allowed in XML 1.0
// documents, so Windows can always parse the toast payload.
func stripInvalidXML(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return r
		case r < 0x20, r == 0xFFFE, r == 0xFFFF:
			return -1
		case r >= 0xD800 && r <= 0xDFFF:
			return -1
		}
		return r
	}, value)
}
