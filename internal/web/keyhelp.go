package web

import (
	"strings"

	"kontor/internal/i18n"
)

// keyHint is one line of the keys of DESIGN.md, in the list "?" opens and in
// "So arbeitet der Eingang".
type keyHint struct {
	caps  []string // what stands on the keys; "keys.cap.…" is translated
	join  string   // between the caps: " ", "+" or "–"
	words string   // the text of what they do
	// Needs is what a page must show for the keys to work there, as
	// kontor.css knows it; "" every page.
	Needs string
}

// Caps are what the keys read.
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
	return i18n.T(lang, k.words)
}

func hint(needs, join, words string, caps ...string) keyHint {
	return keyHint{Needs: needs, join: join, words: words, caps: caps}
}

// What a page must show for a key to work.
const (
	needsItem   = "item"   // something J and K go to
	needsAlbum  = "album"  // an album of the inbox
	needsBook   = "book"   // a book of the inbox
	needsHits   = "hits"   // releases to choose from
	needsPick   = "pick"   // albums to tick
	needsSearch = "search" // a search field
	needsPlayer = "player" // something that plays
	needsStamp  = "stamp"  // the editor of lyrics with times
)

var (
	albumKeys = hint(needsItem, " ", "keys.album", "J", "K")
	playKey   = hint(needsPlayer, " ", "keys.play", "P")
	muteKey   = hint(needsPlayer, " ", "keys.mute", "M")
	bookKey   = hint(needsBook, " ", "keys.book", "↵")
	// What the keys do with an album of the inbox.
	musicKeys = []keyHint{
		hint(needsAlbum, " ", "keys.preview", "↵"),
		hint(needsHits, "–", "keys.choose", "1", "9"),
		hint(needsPick, " ", "keys.pick", "X", "keys.cap.space"),
		hint(needsPick, "+", "inbox.previewmany", "keys.cap.shift", "↵"),
	}
)

// Keys are those of the inbox, by what waits under the tab shown.
func (v inboxView) Keys() []keyHint {
	music, books := len(v.Results) > 0 && v.Art != artBooks, len(v.Books) > 0 && v.Art != artMusic
	if !music && !books {
		return nil
	}

	out := []keyHint{albumKeys}
	if music {
		for _, key := range musicKeys {
			if key.Needs != needsPick || v.Pick {
				out = append(out, key)
			}
		}
	}
	if books {
		out = append(out, bookKey)
	}
	if music {
		out = append(out, playKey, muteKey)
	}
	return out
}

// pageKeys are the lines of the list "?" opens. All pages have all: what is
// shown there may come and go without a new page, so kontor.css hides the rest.
func pageKeys() []keyHint {
	out := []keyHint{
		hint("", " ", "keys.quick", "keys.cap.ctrl", "K"),
		hint("", " ", "keys.help", "?"),
		hint(needsSearch, " ", "keys.search", "/"),
		albumKeys,
	}
	out = append(out, musicKeys...)
	return append(out, bookKey, playKey, muteKey, hint(needsStamp, "+", "lyrics.settime", "keys.cap.ctrl", "↵"))
}
