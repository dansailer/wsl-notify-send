package main

import (
	"encoding/xml"
	"strings"
	"testing"
)

// toastXML builds a toast without a click action.
func toastXML(title, body, icon string, long, silent bool) string {
	return toast{Title: title, Body: body, Icon: icon, Long: long, Silent: silent}.xml()
}

func TestToastXMLLaunchesFocusProtocol(t *testing.T) {
	got := toast{Title: "Done", Launch: focusLaunchURI(`a&b "c" <d>`)}.xml()
	var parsed struct {
		ActivationType string `xml:"activationType,attr"`
		Launch         string `xml:"launch,attr"`
	}
	if err := xml.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("toast XML is not well formed: %v\n%s", err, got)
	}
	if parsed.ActivationType != "protocol" {
		t.Fatalf("activationType = %q", parsed.ActivationType)
	}
	title, err := parseFocusURI(parsed.Launch)
	if err != nil || title != `a&b "c" <d>` {
		t.Fatalf("launch = %q: title %q, %v", parsed.Launch, title, err)
	}

	plain := toastXML("Done", "", "", false, true)
	if strings.Contains(plain, "activationType") || strings.Contains(plain, "launch=") {
		t.Fatalf("toast without click action has one: %s", plain)
	}
}

func TestToastXMLEscapesTextAndAttributes(t *testing.T) {
	got := toastXML(`A & B <c> "d" 'e'`, "line1\nline2 ]]> end", `C:\icons\a&b.png`, false, true)

	if !strings.Contains(got, "A &amp; B &lt;c&gt;") || strings.Contains(got, "<c>") {
		t.Fatalf("title not escaped: %s", got)
	}
	if !strings.Contains(got, `src="C:\icons\a&amp;b.png"`) {
		t.Fatalf("icon not escaped: %s", got)
	}

	var parsed struct {
		Duration string   `xml:"duration,attr"`
		Texts    []string `xml:"visual>binding>text"`
		Images   []struct {
			Src string `xml:"src,attr"`
		} `xml:"visual>binding>image"`
	}
	if err := xml.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("toast XML is not well formed: %v\n%s", err, got)
	}
	if parsed.Duration != "short" || len(parsed.Texts) != 2 || len(parsed.Images) != 1 {
		t.Fatalf("parsed = %#v", parsed)
	}
	if parsed.Texts[0] != `A & B <c> "d" 'e'` || parsed.Texts[1] != "line1\nline2 ]]> end" {
		t.Fatalf("texts = %q", parsed.Texts)
	}
	if parsed.Images[0].Src != `C:\icons\a&b.png` {
		t.Fatalf("image = %q", parsed.Images[0].Src)
	}
}

func TestToastXMLDurationAudioAndOptionalParts(t *testing.T) {
	long := toastXML("Title", "", "", true, false)
	if !strings.Contains(long, `duration="long"`) || !strings.Contains(long, "Notification.Default") {
		t.Fatalf("long toast = %s", long)
	}
	if strings.Contains(long, "<image") || strings.Count(long, "<text>") != 1 {
		t.Fatalf("unexpected optional parts: %s", long)
	}

	silent := toastXML("Title", "Body", "icon.png", false, true)
	if !strings.Contains(silent, `<audio silent="true"/>`) || !strings.Contains(silent, `duration="short"`) {
		t.Fatalf("silent toast = %s", silent)
	}
}

func TestToastXMLDropsInvalidCharacters(t *testing.T) {
	got := toastXML("a\x00b\x1fc", "", "", false, true)
	if !strings.Contains(got, "<text>abc</text>") {
		t.Fatalf("invalid characters kept: %q", got)
	}
	if err := xml.Unmarshal([]byte(got), new(struct{})); err != nil {
		t.Fatalf("toast XML is not well formed: %v", err)
	}
}

func TestToastXMLTruncatesLongText(t *testing.T) {
	long := strings.Repeat("ä", maxToastText+50)
	got := toastXML(long, "short", "", false, true)
	want := strings.Repeat("ä", maxToastText-1) + "…"
	if !strings.Contains(got, "<text>"+want+"</text>") {
		t.Fatalf("long title was not truncated to %d characters: %s", maxToastText, got[:200])
	}
	if !strings.Contains(got, "<text>short</text>") {
		t.Fatalf("short body changed: %s", got)
	}
	exact := strings.Repeat("b", maxToastText)
	if truncateText(exact) != exact {
		t.Fatal("text of exactly maxToastText characters was truncated")
	}
}
