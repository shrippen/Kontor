package web

import (
	"cmp"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
)

var funcs = template.FuncMap{
	"entryURL":     entryAt,
	"mbURL":        templateMBURL,
	"pairURL":      pairAt,
	"moved":        moved,
	"inLibrary":    libraryPlace,
	"told":         func(lang i18n.Lang, text said) string { return text.in(lang) },
	"title":        changeTitle,
	"wish":         func(lang i18n.Lang, r historyRow) string { return r.in(lang) },
	"line":         lineTitle,
	"offs":         lineOffs,
	"many":         func(lang i18n.Lang, key string, count int) string { return many(key, count).in(lang) },
	"setupChoice":  setupChoice,
	"setupWhat":    setupWhat,
	"setupSaid":    setupSaid,
	"dayName":      func(lang i18n.Lang, t time.Time) string { return dayName(lang, time.Now(), t) },
	"hour":         func(t time.Time) string { return t.Format("15:04") },
	"kpi":          unit,
	"runURL":       runLink,
	"swapRows":     swapRows,
	"briefly":      briefly,
	"shownNames":   shownNames,
	"foldedNames":  foldedNames,
	"shownFiles":   shownFiles,
	"foldedFiles":  foldedFiles,
	"filesNamed":   filesNamed,
	"trashed":      func(flow change.Flow) bool { return flow.To == model.RootTrash },
	"placeName":    placeName,
	"inboxFolder":  inboxFolder,
	"arrivalURL":   arrivalAt,
	"t":            func(lang i18n.Lang, key string, args ...any) string { return i18n.T(lang, key, args...) },
	"num":          number,
	"khz":          khz,
	"num64":        func(lang i18n.Lang, n int64) string { return number(lang, int(n)) },
	"clock":        clock,
	"offeredURL":   offeredCover,
	"lengthOff":    lengthOff,
	"albumURL":     albumPath,
	"artistURL":    artistURL,
	"copyName":     copyName,
	"folderURL":    folderPath,
	"size":         size,
	"coverURL":     coverPath,
	"musicCover":   musicCoverAt,
	"planCover":    planCoverAt,
	"editURL":      editURL,
	"endingURL":    endingURL,
	"coverPage":    coverPageURL,
	"portraitURL":  portraitURL,
	"pictureURL":   pictureURL,
	"wholeURL":     wholeURL,
	"actionURL":    actionURL,
	"i64":          func(n int) int64 { return int64(n) },
	"compareURL":   compareURL,
	"withFinding":  withFinding,
	"lyricsURL":    lyricsURL,
	"textURL":      textURL,
	"lyricLines":   lines,
	"compareError": compareError,
	"editError":    editError,
	"plainText":    plainText,
	"plainErr":     plainErr,
	"unreadySaid":  unreadySaid,
	"led":          led,
	"wrongEnding":  wrongEnding,
	"keptText":     keptText,
	"tagLabel":     tagLabel,
	"shelfURL":     shelfPath,
	"careURL":      carePath,
	"bookURL":      bookPath,
	"bookEditURL":  bookEditPath,
	"thumbURL":     thumbPath,
	"inboxListURL": inboxListURL, "bookListURL": bookListURL, "arrivalListURL": arrivalListURL,
	"stateURL":    stateURL,
	"scanText":    scanText,
	"series":      series,
	"people":      func(names []string) string { return strings.Join(names, ", ") },
	"path":        escapePath,
	"base":        path.Base,
	"dir":         path.Dir,
	"css":         func(s string) template.CSS { return template.CSS(s) },
	"add":         func(a, b int) int { return a + b },
	"str":         func(v any) string { return fmt.Sprint(v) },
	"list":        func(items ...any) []any { return items },
	"dict":        dict,
	"spaces":      shownSpaces,
	"facetName":   facetName,
	"genres":      library.Genres,
	"genreURL":    genreURL,
	"build":       func() string { return build() },
	"format":      formatName,
	"rest":        func(items []string) []string { return items[1:] },
	"decade":      decade,
	"typeName":    typeName,
	"plainURL":    func(folder string) string { return plainPath + "?album=" + url.QueryEscape(folder) },
	"parts":       func(path string) []string { return strings.Split(path, "/") },
	"percent":     percent,
	"pill":        pill,
	"tagState":    tagState,
	"rate":        rate,
	"loudness":    loudness,
	"when":        when,
	"coming":      func(lang i18n.Lang, t time.Time) string { return coming(lang, time.Now(), t) },
	"retrySaid":   retrySaid,
	"day":         day,
	"span":        span,
	"since":       func(lang i18n.Lang, t time.Time) template.HTML { return sinceTag(lang, time.Now(), t) },
	"laneName":    laneName,
	"spoken":      languageName,
	"kindName":    kindName,
	"fetchReason": fetchReason,
	"leftovers":   bookcare.LeftOvers,
	"shelved":     libraryPlace,
	"whyKept":     whyKept,
	"refusedText": refusedText,
	"skippedSaid": skippedSaid,
	"hidden":      func(name string) bool { return strings.Contains("/"+name, "/.") },
	"first":       func(names []string) []string { return names[:min(len(names), namesShown)] },
	"others":      func(names []string) []string { return names[min(len(names), namesShown):] },
}

// languageName is that of a language as sources and tags write it ("german"),
// in the reader's words; one without a name stays as it is.
func languageName(lang i18n.Lang, value string) string {
	key := "spoken." + strings.ToLower(value)
	if name := i18n.T(lang, key); value != "" && name != key {
		return name
	}
	return value
}

// namesShown is how many of the files that hold books back show before the list
// folds, and how many of the books.
const namesShown = 5

// laneName is a folder of the inbox for people, with its name.
func laneName(lang i18n.Lang, lane string) string { return i18n.T(lang, "lane."+lane) }

// libraryPlace is a folder of the library as model.Place writes it.
func libraryPlace(folder string) string { return string(model.RootLibrary) + ":" + folder }

// tagState is the Kante state of the pill for a changed tag.
func tagState(kind change.TagKind) string {
	switch kind {
	case change.TagNew:
		return "ok"
	case change.TagRemoved:
		return "bad"
	}
	return "warn"
}

// pill is the Kante state of a change's pill (`.pill[data-state]`).
func pill(state model.ChangeState) string {
	switch state {
	case model.StateApplied:
		return "applied"
	case model.StateUndone, model.StatePlanned:
		return "off"
	case model.StateRunning, model.StateReverting:
		return "run"
	}
	return "failed"
}

// when writes the day and time a change was made.
func when(lang i18n.Lang, t time.Time) string {
	if lang == i18n.German {
		return t.Format("02.01.2006 15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// coming writes when something is to happen; what is due, as after a restart,
// is "soon" rather than a time of the past.
func coming(lang i18n.Lang, now, t time.Time) string {
	if !t.After(now) {
		return i18n.T(lang, "inbox.soon")
	}
	return when(lang, t)
}

// day writes a date as far as it is known: 2026, 2026-12 or 2026-12-23.
//
//	de: 2026-12-23 -> 23.12.2026, 2026-12 -> 12.2026
func day(lang i18n.Lang, date string) string {
	if lang != i18n.German {
		return date
	}
	parts := strings.Split(date, "-")
	slices.Reverse(parts)
	return strings.Join(parts, ".")
}

// decade names a board of the shelf: "1990er", "1990s", or "no year".
func decade(lang i18n.Lang, d int) string {
	if d < 0 {
		return i18n.T(lang, "shelf.noyear")
	}
	return i18n.T(lang, "shelf.years", strconv.Itoa(d))
}

// coverPath is the address of an album's cover.
func coverPath(folder string) string { return "/cover/" + escapePath(folder) }

// albumPath is the address of an album's page.
func albumPath(folder string) string { return "/album/" + escapePath(folder) }

// folderPath is the address of a folder of the library, "." for the top.
func folderPath(folder string) string {
	if folder == "." {
		return foldersPath
	}
	return foldersPath + "/" + escapePath(folder)
}

// top is the folder of what lies right in a music or book folder. An address
// cannot hold it, as a browser drops "/.": there it is "" (/album/), which no
// real folder is called. escapePath writes addresses, folderOf reads them.
const top = "."

// escapePath escapes each folder of a path, keeping the slashes.
func escapePath(folder string) string {
	if folder == top {
		return ""
	}
	parts := strings.Split(folder, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func folderOf(r *http.Request) string { return cmp.Or(r.PathValue("folder"), top) }

// number writes 126368 as "126.368" in German and "126,368" in English.
func number(lang i18n.Lang, n int) string {
	sep := ","
	if lang == i18n.German {
		sep = "."
	}
	digits := strconv.Itoa(n)
	var out strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteString(sep)
		}
		out.WriteRune(d)
	}
	return out.String()
}

// clock writes a length as "3:07", or "1:02:07" from an hour on.
func clock(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// span writes a long duration roughly: "1.234 h", below an hour "42 min".
func span(lang i18n.Lang, d time.Duration) string {
	if d < time.Hour {
		return number(lang, int(d.Minutes())) + " min"
	}
	return number(lang, int(d.Hours())) + " h"
}

// genreURL is the wall with the albums of a genre.
func genreURL(name string) string { return "/bibliothek?" + genreParam + "=" + url.QueryEscape(name) }

// facetName names a value to filter by: a decade, or a quality or reach of
// lyrics.
func facetName(lang i18n.Lang, value string) string {
	if d, err := strconv.Atoi(value); err == nil {
		return decade(lang, d)
	}
	return i18n.T(lang, "value."+value)
}

// formatNames are the usual names of the formats whose name is not just what
// TagLib or the end of a file name says, in capitals.
var formatNames = map[string]string{
	"mpeg":         "MP3",
	"pcm":          "WAV/AIFF",
	"opus":         "Opus",
	"vorbis":       "Ogg Vorbis",
	"speex":        "Speex",
	"musepack":     "Musepack",
	"wavpack":      "WavPack",
	"shorten":      "Shorten",
	"ape":          "Monkey’s Audio",
	"tta":          "True Audio",
	"asf":          "WMA",
	"wma1":         "WMA 1",
	"wma2":         "WMA 2",
	"wma9pro":      "WMA Pro",
	"wma9lossless": "WMA Lossless",
}

// formatName names the format of an album, a track ("mpeg" is MP3) or the
// files of a book ("m4b" is M4B).
func formatName(lang i18n.Lang, format string) string {
	switch format {
	case "":
		return i18n.T(lang, "stats.unknown")
	case model.CodecMixed:
		return i18n.T(lang, "value.mixed")
	}
	if name := formatNames[format]; name != "" {
		return name
	}
	return strings.ToUpper(format)
}

const (
	hzPerKHz = 1000
	// lossyDepth is the bit depth of a lossy track: none.
	lossyDepth = 0
)

// khz writes 19500 as "19,5 kHz" in German and "19.5 kHz" in English.
func khz(lang i18n.Lang, hz int) string {
	out := strconv.FormatFloat(float64(hz)/hzPerKHz, 'f', -1, 64)
	if lang == i18n.German {
		out = strings.Replace(out, ".", ",", 1)
	}
	return out + " kHz"
}

// rate writes what a sound holds of its quality: "96 kHz, 24 bit" for
// lossless, "44,1 kHz, 192 kbit/s" for lossy.
func rate(lang i18n.Lang, s model.Sound) string {
	var parts []string
	if s.SampleRate > 0 {
		parts = append(parts, khz(lang, s.SampleRate))
	}
	if s.BitDepth > lossyDepth {
		parts = append(parts, strconv.Itoa(s.BitDepth)+" bit")
	}
	if s.BitDepth == lossyDepth && s.Bitrate > 0 {
		parts = append(parts, strconv.Itoa(s.Bitrate)+" kbit/s")
	}
	return strings.Join(parts, ", ")
}

// dict makes a value with these names, for a block that reads them: names and
// values in turn.
func dict(pairs ...any) map[string]any {
	out := make(map[string]any, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out[pairs[i].(string)] = pairs[i+1]
	}
	return out
}

// shownSpaces makes the spaces at the ends of a block of a path visible:
// " - " -> "␣-␣", "Various Artists " -> "Various Artists␣".
func shownSpaces(text string) string {
	core := strings.Trim(text, " ")
	lead := len(text) - len(strings.TrimLeft(text, " "))
	return strings.Repeat("␣", lead) + core + strings.Repeat("␣", len(text)-lead-len(core))
}

// loudness says which of two versions is louder; under half a dB neither.
func loudness(lang i18n.Lang, louder float64, first, second string) string {
	const same = 0.5
	if math.Abs(louder) < same {
		return i18n.T(lang, "twice.loud.same")
	}
	name := first
	if louder < 0 {
		name = second
	}
	amount := strconv.FormatFloat(math.Abs(louder), 'f', 1, 64)
	if lang == i18n.German {
		amount = strings.Replace(amount, ".", ",", 1)
	}
	return i18n.T(lang, "twice.loud.more", name, amount)
}
