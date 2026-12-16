package main

import (
	"encoding/xml"
	"strings"
	"unicode/utf8"
)

// toastXML builds the Windows toast payload (ToastGeneric template).
// Text is escaped by encoding/xml; characters that XML 1.0 cannot represent
// are dropped.
// maxToastText is the longest title or body sent to Windows. Toasts show only
// a few lines, and Windows limits the size of a process environment block,
// which carries the payload to PowerShell.
const maxToastText = 1024

func toastXML(title, body, icon string, long, silent bool) string {
	title = truncateText(title)
	body = truncateText(body)
	var b strings.Builder
	b.WriteString(`<toast duration="`)
	if long {
		b.WriteString("long")
	} else {
		b.WriteString("short")
	}
	b.WriteString(`"><visual><binding template="ToastGeneric">`)
	if icon != "" {
		b.WriteString(`<image placement="appLogoOverride" src="`)
		b.WriteString(escapeXML(icon))
		b.WriteString(`"/>`)
	}
	b.WriteString("<text>")
	b.WriteString(escapeXML(title))
	b.WriteString("</text>")
	if body != "" {
		b.WriteString("<text>")
		b.WriteString(escapeXML(body))
		b.WriteString("</text>")
	}
	b.WriteString("</binding></visual>")
	if silent {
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
