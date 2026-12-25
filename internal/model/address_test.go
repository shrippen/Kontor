package model

import (
	"slices"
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

func TestKeys(t *testing.T) {
	for address, want := range map[string]struct{ has, lacks []string }{
		"https://shop.example/a?id=12&sig=ab%2fcd+efg&raw-key-1234#frag-secret&page=2": {
			has: []string{"ab%2fcd+efg", "ab%2Fcd+efg", "ab/cd+efg", "ab/cd efg", "ab%2Fcd%20efg", "ab%2Fcd%2Befg",
				"raw-key-1234", "frag-secret", "page=2"},
			lacks: []string{"12", "id=12", "2"},
		},
		"https://shop.example/a?id=7&t=k3y9z&ref=example&l=#top": {
			has:   []string{"t=k3y9z", "ref=example"},
			lacks: []string{"k3y9z", "example", "top", "", "l="},
		},
		"https://shop.example/a?id=7": {},
		"":                            {},
	} {
		got := Keys(address)
		for _, key := range want.has {
			if !slices.Contains(got, key) {
				t.Errorf("%q lacks %q: %q", address, key, got)
			}
		}
		for _, word := range want.lacks {
			if slices.Contains(got, word) {
				t.Errorf("%q hides %q: %q", address, word, got)
			}
		}
		if len(want.has) == 0 && len(got) > 0 {
			t.Errorf("%q: %q", address, got)
		}
	}
}
