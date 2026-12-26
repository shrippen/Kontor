package lrc_test

import (
	"reflect"
	"testing"
	"time"

	"kontor/internal/lrc"
)

const song = "[ar:Ann]\r\n[offset:+100]\r\n\r\n[00:12.00]Fog on the water\r\n[00:14.5]<00:14.50>Fog <00:15.00>on\r\nno time\r\n"

// What is not a time stays byte for byte.
func TestRoundTrip(t *testing.T) {
	for _, text := range []string{song, "", "a", "a\n", "a\n\n", "[00:01.00]x\n[bad]\n", "a\r\nb\nc", "a\nb\r\n"} {
		if got := lrc.Parse(text).String(); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
}

func TestShift(t *testing.T) {
	tests := []struct {
		name, text string
		by         time.Duration
		span       lrc.Span
		want       string
	}{
		{"later, words too", song, 2 * time.Second, lrc.Span{},
			"[ar:Ann]\r\n[offset:+100]\r\n\r\n[00:14.00]Fog on the water\r\n[00:16.5]<00:16.50>Fog <00:17.00>on\r\nno time\r\n"},
		{"never below 0", "[00:01.00]a\n[00:05.00]<00:06.00>b", -3 * time.Second, lrc.Span{}, "[00:00.00]a\n[00:02.00]<00:03.00>b"},
		{"minutes carry", "[00:59.90]a", 200 * time.Millisecond, lrc.Span{}, "[01:00.10]a"},
		{"one line", "[00:01.00]a\n[00:02.00]b\n[00:03.00]c", time.Second, lrc.Span{From: 2 * time.Second, To: 2 * time.Second}, "[00:01.00]a\n[00:03.00]b\n[00:03.00]c"},
		{"from on", "[00:01.00]a\n[00:02.00]b", time.Second, lrc.Span{From: 2 * time.Second}, "[00:01.00]a\n[00:03.00]b"},
		{"several times", "[00:01.00][01:00.00]c", time.Second, lrc.Span{}, "[00:02.00][01:01.00]c"},
		{"words alone", "[00:01.00]a\n<00:02.00>b\nc", 500 * time.Millisecond, lrc.Span{}, "[00:01.50]a\n<00:02.50>b\nc"},
		{"words alone, outside", "<00:02.00>b\n<00:05.00>c", time.Second, lrc.Span{From: 4 * time.Second}, "<00:02.00>b\n<00:06.00>c"},
		{"places grow", "[00:01]a\n[00:02:5]b", 250 * time.Millisecond, lrc.Span{}, "[00:01.25]a\n[00:02:75]b"},
	}
	for _, tt := range tests {
		if got := lrc.Parse(tt.text).Shift(tt.by, tt.span).String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCheck(t *testing.T) {
	text := "[ti:x]\n[00:10.00]a\n[00:05.00]b\n[00:99.00]c\n[0:1]d\n[00:11.00]<00:xx>e\n[00:12.00][00:01.00]chorus\n[00:13.00]f"
	want := []lrc.Problem{
		{Line: 3, Flaw: lrc.Order, Text: "[00:05.00]b"},
		{Line: 4, Flaw: lrc.Unreadable, Text: "[00:99.00]c"},
		{Line: 5, Flaw: lrc.Unreadable, Text: "[0:1]d"},
		{Line: 6, Flaw: lrc.Unreadable, Text: "[00:11.00]<00:xx>e"},
	}
	if got := lrc.Parse(text).Check(); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

// A bracket and a digit is not yet a time: "[2x]", "[1. Strophe]".
func TestCheckNotTimes(t *testing.T) {
	text := "[2x] La la\n[1. Strophe]\n[00:01.00][3x] La\n[1, 2, 3]\n[2]"
	if got := lrc.Parse(text).Check(); got != nil {
		t.Errorf("%+v", got)
	}
}

func TestKinds(t *testing.T) {
	plain, lines, words := lrc.Parse("a\n[ar:x]"), lrc.Parse("[00:01.00]a"), lrc.Parse("[00:01.00]<00:01.10>a")
	if plain.Timed() || !lines.Timed() || lines.Words() || !words.Words() {
		t.Error("kinds are told wrong")
	}
}

func TestLike(t *testing.T) {
	if got := lrc.Parse("a\r\nb\r\n").Like("c\nd"); got != "c\r\nd\r\n" {
		t.Errorf("%q", got)
	}
	if got := lrc.Parse("a").Like("c\r\nd\r\n"); got != "c\nd" {
		t.Errorf("%q", got)
	}
}

// Each line of a file with mixed endings keeps its own.
func TestLikeMixed(t *testing.T) {
	if got := lrc.Parse("a\r\nb\nc").Like("d\ne\nf"); got != "d\r\ne\nf" {
		t.Errorf("%q", got)
	}
}

func TestParseTime(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"83": 83 * time.Second, "1,5": 1500 * time.Millisecond, "-0.25": -250 * time.Millisecond,
		"01:23.45": time.Minute + 23450*time.Millisecond, "+2": 2 * time.Second,
	} {
		if got, ok := lrc.ParseTime(text); !ok || got != want {
			t.Errorf("%q: %v %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "x", "1:75", "--1", "1:2:3"} {
		if _, ok := lrc.ParseTime(text); ok {
			t.Errorf("%q was read", text)
		}
	}
}
