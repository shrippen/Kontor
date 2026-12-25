package model

import (
	"strings"
	"testing"
)

func TestWebPage(t *testing.T) {
	const longest = 40
	good := "https://shop.example/album?id=12#top"
	for text, want := range map[string]string{
		good:                         good,
		"http://shop.example":        "http://shop.example",
		"":                           "",
		"shop.example/album":         "",
		"ftp://shop.example/album":   "",
		"javascript:alert(1)":        "",
		"https:///album":             "",
		"https://me:pw@shop.example": "",
		"https://me@shop.example":    "",
		"https://shop.example/%zz":   "",
		"https://shop.example/" + strings.Repeat("a", longest): "",
	} {
		got := ""
		if page := WebPage(text, longest); page != nil {
			got = page.String()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestHideKeys(t *testing.T) {
	const address = "https://shop.example/a?id=12&sig=ab%2Fcdefg&raw-key-1234&l=de#frag-secret"
	for text, want := range map[string]string{
		"no " + address + " found": "no https://shop.example/a?id=12 found",
		"ab%2Fcdefg, ab/cdefg":     "***, ***",
		"raw-key-1234 frag-secret": "*** ***",
		"de 12 id":                 "de 12 id",
	} {
		if got := HideKeys(text, address); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got := HideKeys("as it was", ""); got != "as it was" {
		t.Error(got)
	}
}
