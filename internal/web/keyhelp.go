package web

import (
	"slices"
	"strings"

	"kontor/internal/i18n"
)

// keyHint is one line of the keys of DESIGN.md, in the list "?" opens and in
// "So arbeitet der Eingang".
type keyHint struct {
	caps  []string // what stands on the keys; "keys.cap.…" is translated
	join  string   // between the caps: " ", "+" or "–"
	words []string // texts of what they do
	// Needs is what a page must show for the keys to work there, as
	// kontor.css knows it; "" every page.
	Needs string
}

// Caps and Join are what the keys read.
func (k keyHint) Caps(lang i18n.Lang) []string {
	out := make([]string, len(k.caps))
	for i, key := range k.caps {
		if out[i] = key; strings.HasPrefix(key, "keys.cap.") {
			out[i] = i18n.T(lang, key)
		}
	}
	return out
}

// Join is what stands between two keys of one line.
func (k keyHint) Join() string { return k.join }

// Does says what the keys do.
func (k keyHint) Does(lang i18n.Lang) string {
	out := make([]string, len(k.words))
	for i, key := range k.words {
		out[i] = i18n.T(lang, key)
	}
	return strings.Join(out, ", ")
}

func hint(needs, join, words string, caps ...string) keyHint {
	return keyHint{Needs: needs, join: join, words: []string{words}, caps: caps}
}

// What a page must show for a key to work.
const (
	needsItem   = "item"   // something J and K go to
	needsSearch = "search" // a search field
	needsPlayer = "player" // something that plays
	needsStamp  = "stamp"  // the editor of lyrics with times
)

var (
	albumKeys = hint(needsItem, " ", "keys.album", "J", "K")
	playKey   = hint(needsPlayer, " ", "keys.play", "P")
)

// Keys are those of the inbox, by what waits in it.
func (v inboxView) Keys() []keyHint {
	music, books := len(v.Results) > 0, len(v.Books) > 0
	if !music && !books {
		return nil
	}

	enter := hint("", " ", "keys.book", "↵")
	if music {
		enter.words = []string{"keys.preview"}
		if books {
			enter.words = append(enter.words, "keys.book")
		}
	}
	out := []keyHint{albumKeys, enter}
	if !music {
		return out
	}

	out = append(out, hint("", "–", "keys.choose", "1", "9"))
	if v.Pick {
		out = append(out, hint("", " ", "keys.pick", "X", "keys.cap.space"),
			hint("", "+", "inbox.previewmany", "keys.cap.shift", "↵"))
	}
	return append(out, playKey)
}

// pageKeys are the lines of the list "?" opens on a page with this data.
func pageKeys(data any) []keyHint {
	out := []keyHint{
		hint("", " ", "keys.quick", "keys.cap.ctrl", "K"),
		hint("", " ", "keys.help", "?"),
		hint(needsSearch, " ", "keys.search", "/"),
	}
	if v, ok := data.(inboxView); ok {
		out = append(out, v.Keys()...)
	}

	has := func(cap string) bool {
		return slices.ContainsFunc(out, func(k keyHint) bool { return k.caps[0] == cap })
	}
	if !has("J") {
		out = append(out, albumKeys)
	}
	if !has("P") {
		out = append(out, playKey)
	}
	return append(out, hint(needsStamp, "+", "lyrics.settime", "keys.cap.ctrl", "↵"))
}
