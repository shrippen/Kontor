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
