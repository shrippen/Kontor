// Package lrc reads, shifts and writes lyrics with times (Y-02, Y-05). Pure.
//
//	[ar:Ann]                      a header: kept
//	[00:12.00]Fog on the water    a line with its time
//	[00:14.00]<00:14.10>Fog <00:15.00>on    with times of words (.elrc)
//
// Only times are ever rewritten: every other letter of a text stays.
package lrc

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	// lineTime matches one time at the start of a line, "[01:23.45]".
	lineTime = regexp.MustCompile(`^\s*\[(\d+):(\d{2})(?:([.:])(\d+))?\]`)
	// wordTime matches the time of a word, "<01:23.45>".
	wordTime = regexp.MustCompile(`<(\d+):(\d{2})(?:([.:])(\d+))?>`)
	// likeTime is what was meant to be a time: a bracket, digits and what
	// parts them from seconds, "[1:2]", "[00.12]"; not "[2x]" or "[1. Strophe]".
	likeTime = regexp.MustCompile(`^\s*\[\s*-?\d+\s*(:\s*[\d\]]|[.,;]\d)`)
	likeWord = regexp.MustCompile(`<\d+:[^>]*>`)
	typed    = regexp.MustCompile(`^(?:(\d+):)?(\d+)(?:[.,](\d+))?$`)
)

const (
	perMinute = 60
	// shownDigits is how many places a second gets that had none and needs some.
	shownDigits = 2
	// maxDigits is the most places a time is read with: nanoseconds.
	maxDigits = 9
)

// Text is the lines of a lyrics file.
type Text struct {
	lines []string
	ending
}

// ending is how the file ends its lines, to write it as it was.
type ending struct {
	crlf  []bool // of each line that has an end: "\r\n", else "\n"
	most  bool   // the end of a line that had none: "\r\n" if any line has it
	final bool
}

// Parse reads a text; String gives it back byte for byte.
func Parse(text string) Text {
	var out Text
	text, out.final = strings.CutSuffix(text, "\n")
	out.lines = strings.Split(text, "\n")

	ended := len(out.lines)
	if !out.final {
		ended--
	}
	out.crlf = make([]bool, ended)
	for i := range out.crlf {
		out.lines[i], out.crlf[i] = strings.CutSuffix(out.lines[i], "\r")
		out.most = out.most || out.crlf[i]
	}
	return out
}

func (t Text) String() string {
	var out strings.Builder
	for i, line := range t.lines {
		out.WriteString(line)
		if i == len(t.lines)-1 && !t.final {
			break
		}
		if t.returns(i) {
			out.WriteByte('\r')
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// returns says whether line i ends in "\r\n".
func (t Text) returns(i int) bool {
	if i < len(t.crlf) {
		return t.crlf[i]
	}
	return t.most
}

// Like writes new content with the line endings of t, as a form sends it.
//
//	t ends "\r\n": "a\nb" ─► "a\r\nb\r\n"
func (t Text) Like(content string) string {
	out := Parse(content)
	out.ending = t.ending
	return out.String()
}

// Timed says whether a line has a time.
func (t Text) Timed() bool {
	for _, line := range t.lines {
		if lineTime.MatchString(line) {
			return true
		}
	}
	return false
}

// Words says whether words have times of their own: such a text is an .elrc.
func (t Text) Words() bool {
	for _, line := range t.lines {
		if wordTime.MatchString(line) {
			return true
		}
	}
	return false
}

// Flaw is what is wrong with a time.
type Flaw string

const (
	Unreadable Flaw = "unreadable" // no time, though meant as one
	Order      Flaw = "order"      // earlier than the line before
)

// Problem is a line with a flaw, counted from 1.
type Problem struct {
	Line int
	Flaw Flaw
	Text string
}

// Check names the lines whose times are unreadable or out of order. A line
// with several times ("[00:10.00][01:30.00]chorus") is left out of the order.
func (t Text) Check() (out []Problem) {
	last := time.Duration(-1)
	for i, line := range t.lines {
		times, rest := leading(line)
		if badTime(times, rest) {
			out = append(out, Problem{Line: i + 1, Flaw: Unreadable, Text: line})
			continue
		}
		if len(times) != 1 {
			continue
		}
		at, _ := value(times[0])
		if at < last {
			out = append(out, Problem{Line: i + 1, Flaw: Order, Text: line})
		}
		last = at
	}
	return out
}

// badTime says whether a line has something meant as a time that is none.
func badTime(times []string, rest string) bool {
	if likeTime.MatchString(rest) {
		return true
	}
	for _, one := range times {
		if _, ok := value(one); !ok {
			return true
		}
	}
	for _, word := range likeWord.FindAllString(rest, -1) {
		if _, ok := value(word); !ok || !wordTime.MatchString(word) {
			return true
		}
	}
	return false
}

// leading splits a line into the times at its start and the rest.
func leading(line string) (times []string, rest string) {
	rest = line
	for {
		found := lineTime.FindString(rest)
		if found == "" {
			return times, rest
		}
		times = append(times, found)
		rest = rest[len(found):]
	}
}

// value reads a time tag of either kind.
func value(tag string) (time.Duration, bool) {
	m := lineTime.FindStringSubmatch(tag)
	if m == nil {
		m = wordTime.FindStringSubmatch(tag)
	}
	if m == nil {
		return 0, false
	}
	return duration(m[1], m[2], m[4])
}

func duration(minutes, seconds, fraction string) (time.Duration, bool) {
	min, err := strconv.Atoi(cmpEmpty(minutes))
	sec, err2 := strconv.Atoi(seconds)
	if err != nil || err2 != nil || (minutes != "" && sec >= perMinute) || len(fraction) > maxDigits {
		return 0, false
	}
	nanos, _ := strconv.Atoi((fraction + "000000000")[:maxDigits])
	return time.Duration(min)*time.Minute + time.Duration(sec)*time.Second + time.Duration(nanos), true
}

func cmpEmpty(minutes string) string {
	if minutes == "" {
		return "0"
	}
	return minutes
}

// ParseTime reads a time or a span as typed: "83", "1,5", "01:23.45", and
// with a minus before it a span back.
func ParseTime(typedTime string) (time.Duration, bool) {
	text, back := strings.CutPrefix(strings.TrimSpace(typedTime), "-")
	text = strings.TrimPrefix(text, "+")
	m := typed.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	out, ok := duration(m[1], m[2], m[3])
	if back {
		out = -out
	}
	return out, ok
}

// Span is a stretch of the song; the zero span is all of it.
type Span struct {
	From, To time.Duration // To 0: to the end
}

func (s Span) has(at time.Duration) bool { return at >= s.From && (s.To == 0 || at <= s.To) }

// Shift moves by d every time of the lines whose first time lies in the span,
// those of their words too, also of lines that have times of words alone; none
// goes below 0.
func (t Text) Shift(d time.Duration, span Span) Text {
	out := Text{lines: make([]string, len(t.lines)), ending: t.ending}
	for i, line := range t.lines {
		out.lines[i] = line
		times, rest := leading(line)
		if at, ok := value(firstTime(times, rest)); !ok || !span.has(at) {
			continue
		}

		var moved strings.Builder
		for _, one := range times {
			moved.WriteString(shifted(one, d))
		}
		moved.WriteString(wordTime.ReplaceAllStringFunc(rest, func(word string) string { return shifted(word, d) }))
		out.lines[i] = moved.String()
	}
	return out
}

// Floored counts the lines a shift by d piles up at 00:00.
func (t Text) Floored(d time.Duration, span Span) (count int) {
	if d >= 0 {
		return 0
	}
	for _, line := range t.lines {
		times, rest := leading(line)
		if at, ok := value(firstTime(times, rest)); ok && span.has(at) && at+d <= 0 {
			count++
		}
	}
	return count
}

// firstTime is the time a line starts at: its own, else that of its first
// word, else "".
func firstTime(times []string, rest string) string {
	if len(times) > 0 {
		return times[0]
	}
	return wordTime.FindString(rest)
}

// shifted writes one tag d later, with as many places as it had, or two where
// it had too few for d.
func shifted(tag string, d time.Duration) string {
	at, ok := value(tag)
	if !ok {
		return tag
	}
	m := lineTime.FindStringSubmatchIndex(tag)
	if m == nil {
		m = wordTime.FindStringSubmatchIndex(tag)
	}
	minutes := tag[m[2]:m[3]]
	sep, digits := ".", 0
	if m[6] >= 0 {
		sep, digits = tag[m[6]:m[7]], m[9]-m[8]
	}
	if d%unit(digits) != 0 {
		digits = max(digits, shownDigits)
	}

	at = max(at+d, 0).Round(unit(digits))
	text := fmt.Sprintf("%0*d:%02d", len(minutes), int(at/time.Minute), int(at/time.Second)%perMinute)
	if digits > 0 {
		text += sep + fmt.Sprintf("%09d", int64(at%time.Second))[:digits]
	}
	// The brackets and what stood before them stay.
	return tag[:m[2]] + text + tag[len(tag)-1:]
}

// unit is the smallest span a number of places can tell.
func unit(digits int) time.Duration {
	out := time.Second
	for range digits {
		out /= 10
	}
	return out
}
