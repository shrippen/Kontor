package match

import (
	"time"

	"kontor/internal/lrc"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// lyricTolerance is how far the length of a found text may be from the
// track's (Y-01).
const lyricTolerance = 3 * time.Second

// SureLyric says whether a found text is for this very track: the source names
// a length within three seconds and the same album. What it does not name is
// unsure.
func SureLyric(q model.LyricQuery, l model.Lyric) bool {
	return fitsLength(q, l) && fitsAlbum(q, l)
}

func fitsLength(q model.LyricQuery, l model.Lyric) bool {
	return l.Length > 0 && q.Length > 0 && (l.Length-q.Length).Abs() <= lyricTolerance
}

func fitsAlbum(q model.LyricQuery, l model.Lyric) bool {
	return l.Album != "" && wrkit.TitleKey(l.Album) == wrkit.TitleKey(q.Album)
}

// Weights of what speaks for a text, the more telling the higher.
const (
	forSure   = 16
	forSynced = 8
	forWords  = 4
	forLength = 2
	forAlbum  = 1
)

// BetterLyric says whether a is to be taken before b: sure before unsure,
// synced before plain (with words before lines), then what fits. A length or
// album the source names and that does not fit counts against it. Of two
// alike the first stays.
func BetterLyric(q model.LyricQuery, a, b model.Lyric) bool { return grade(q, a) > grade(q, b) }

func grade(q model.LyricQuery, l model.Lyric) int {
	out := 0
	if SureLyric(q, l) {
		out += forSure
	}
	text := lrc.Parse(l.Text)
	if text.Timed() {
		out += forSynced
	}
	if text.Words() {
		out += forWords
	}
	out += forLength * judged(l.Length > 0, fitsLength(q, l))
	out += forAlbum * judged(l.Album != "", fitsAlbum(q, l))
	return out
}

// judged is 1 for what is named and fits, -1 for what is named and does not.
func judged(is, fits bool) int {
	switch {
	case !is:
		return 0
	case fits:
		return 1
	}
	return -1
}

// SyncedLyric says whether a text has times.
func SyncedLyric(text string) bool { return lrc.Parse(text).Timed() }

// LyricExt is the file a found text goes into: one with times of words is an
// .elrc (Y-05).
func LyricExt(text string) string {
	if lrc.Parse(text).Words() {
		return model.ExtELRC
	}
	return model.ExtLRC
}
