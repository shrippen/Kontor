package web

import (
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
)

var funcs = template.FuncMap{
	"entryURL":    entryAt,
	"moved":       moved,
	"placeName":   placeName,
	"inboxFolder": inboxFolder,
	"arrivalURL":  arrivalAt,
	"t":           func(lang i18n.Lang, key string, args ...any) string { return i18n.T(lang, key, args...) },
	"num":         number,
	"clock":       clock,
	"offeredURL":  offeredCover,
	"lengthOff":   lengthOff,
	"albumURL":    albumPath,
	"folderURL":   folderPath,
	"size":        size,
	"coverURL":    func(folder string) string { return "/cover/" + escapePath(folder) },
	"editURL":     editURL,
	"editError":   editError,
	"tagLabel":    tagLabel,
	"shelfURL":    shelfPath,
	"careURL":     carePath,
	"bookURL":     bookPath,
	"thumbURL":    thumbPath,
	"stateURL":    stateURL,
	"scanText":    scanText,
	"people":      func(names []string) string { return strings.Join(names, ", ") },
	"path":        escapePath,
	"css":         func(s string) template.CSS { return template.CSS(s) },
	"add":         func(a, b int) int { return a + b },
	"str":         func(v any) string { return fmt.Sprint(v) },
	"list":        func(items ...any) []any { return items },
	"facetName":   facetName,
	"rest":        func(items []string) []string { return items[1:] },
	"decade":      decade,
	"parts":       func(path string) []string { return strings.Split(path, "/") },
	"percent":     percent,
	"pill":        pill,
	"tagState":    tagState,
	"rate":        rate,
	"when":        when,
	"span":        span,
	"month":       month,
	"folded":      func(steps []change.StepView) bool { return len(steps) > foldAfter },
	"kindName":    kindName,
	"fetchReason": fetchReason,
	"holdups":     books.Holdups,
	"leftovers":   books.LeftOvers,
	"hidden":      func(name string) bool { return strings.Contains("/"+name, "/.") },
	"first":       func(names []string) []string { return names[:min(len(names), namesShown)] },
	"others":      func(names []string) []string { return names[min(len(names), namesShown):] },
}

// namesShown is how many of the files that hold books back show before the list
// folds, and how many of the books.
const namesShown = 5

// foldAfter is how many files of a preview show before the list folds.
const foldAfter = 4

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

// decade names a board of the shelf: "1990", or "no year".
func decade(lang i18n.Lang, d int) string {
	if d < 0 {
		return i18n.T(lang, "shelf.noyear")
	}
	return strconv.Itoa(d)
}

// albumPath is the address of an album's page.
func albumPath(folder string) string { return "/album/" + escapePath(folder) }

// folderPath is the address of a folder of the library, "." for the top.
func folderPath(folder string) string {
	if folder == "." {
		return foldersPath
	}
	return foldersPath + "/" + escapePath(folder)
}

// escapePath escapes each folder of a path, keeping the slashes.
func escapePath(folder string) string {
	parts := strings.Split(folder, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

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

// month writes a month of the statistics ("2026-03"), in German "03.2026".
func month(lang i18n.Lang, name string) string {
	year, m, ok := strings.Cut(name, "-")
	if !ok || lang != i18n.German {
		return name
	}
	return m + "." + year
}

// facetName names a value to filter by: a decade, or a quality or reach of
// lyrics.
func facetName(lang i18n.Lang, value string) string {
	if d, err := strconv.Atoi(value); err == nil {
		return decade(lang, d)
	}
	return i18n.T(lang, "value."+value)
}

const (
	hzPerKHz = 1000
	// lossyDepth is the bit depth of a lossy track: none.
	lossyDepth = 0
)

// rate writes what a sound holds of its quality: "96 kHz, 24 bit" for
// lossless, "44,1 kHz, 192 kbit/s" for lossy.
func rate(lang i18n.Lang, s model.Sound) string {
	var parts []string
	if s.SampleRate > 0 {
		khz := strconv.FormatFloat(float64(s.SampleRate)/hzPerKHz, 'f', -1, 64)
		if lang == i18n.German {
			khz = strings.Replace(khz, ".", ",", 1)
		}
		parts = append(parts, khz+" kHz")
	}
	if s.BitDepth > lossyDepth {
		parts = append(parts, strconv.Itoa(s.BitDepth)+" bit")
	}
	if s.BitDepth == lossyDepth && s.Bitrate > 0 {
		parts = append(parts, strconv.Itoa(s.Bitrate)+" kbit/s")
	}
	return strings.Join(parts, ", ")
}
