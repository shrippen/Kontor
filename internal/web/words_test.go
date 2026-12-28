package web

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
)

// Words of audiobooks have no place where music is spoken of, and the other
// way round.
var (
	bookWords  = regexp.MustCompile(`(?i)buch|bücher|\bbooks?\b|audiobook`)
	musicWords = regexp.MustCompile(`(?i)\balbum|\balben|lied|lyric|\bsong|musik|\bmusic`)
	tagOrPath  = regexp.MustCompile(`<[^>]*>|data-[a-z]+="[^"]*\b0\b"`)
)

var langs = []string{"de", "en"}

// Every kind of run is one line of the history, in the words of its library.
// Loudness and spellings are runs of tags.
func TestRunWords(t *testing.T) {
	for _, run := range []struct {
		library string
		deed    change.Deed
		want    string // of 14 done, German
	}{
		{model.MusicLibrary, change.DeedTags, "Tags von 14 Alben geändert"},
		{model.MusicLibrary, change.DeedMove, "14 Alben verschoben"},
		{model.MusicLibrary, change.DeedLyrics, "Liedtexte von 14 Alben geschrieben"},
		{"Novels", change.DeedMove, "14 Hörbücher verschoben"},
		{"Novels", change.DeedText, "Texte von 14 Hörbüchern neu gespeichert"},
	} {
		banned := bookWords
		if run.library != model.MusicLibrary {
			banned = musicWords
		}
		for _, code := range langs {
			lang := i18n.Pick(code)
			for _, sum := range []model.BatchSum{{Done: 0}, {Done: 1}, {Done: 14}, {Batch: model.Batch{Back: true}, Done: 14}} {
				row := historyRow{Line: history.Line{Entry: history.Entry{Change: model.Change{Library: run.library}, Deed: run.deed},
					Run: &history.Run{BatchSum: sum, Deed: run.deed}}}
				got := lineTitle(lang, row)
				if banned.MatchString(got) {
					t.Errorf("%q %s %s %+v: %q", run.library, run.deed, code, sum, got)
				}
				if code == "de" && sum.Done == 14 && !sum.Back && got != run.want {
					t.Errorf("%q %s: %q, want %q", run.library, run.deed, got, run.want)
				}
			}
		}
	}
}

// said is the text of a template of a page, without its markup.
func spoken(t *testing.T, page, name string, data any) string {
	t.Helper()
	var out bytes.Buffer
	if err := parse()[page].ExecuteTemplate(&out, name, data); err != nil {
		t.Fatal(err)
	}
	return tagOrPath.ReplaceAllString(out.String(), " ")
}

// A run under way, stopped or taken back says in the words of its library what
// it works on.
func TestRunPageWords(t *testing.T) {
	for _, code := range langs {
		lang := i18n.Pick(code)
		for _, purpose := range []albumcare.Purpose{albumcare.ForTags, albumcare.ForNames, albumcare.ForMove, albumcare.ForBack, albumcare.ForWords, albumcare.ForLoud} {
			for _, stage := range []albumcare.Stage{albumcare.StagePlanning, albumcare.StageRunning, albumcare.StageDone} {
				data := manyData{Many: albumcare.Many{Purpose: purpose, Stage: stage, Total: 14, Done: 2}, Seen: 2, StandsCount: 2}
				got := spoken(t, "durchgang", "page", view{Lang: lang, Data: data})
				if word := bookWords.FindString(got); word != "" {
					t.Errorf("%s %s %s: %q in %s", code, purpose, stage, word, strings.Join(strings.Fields(got), " "))
				}
			}
		}

		var search manyWordsData
		search.Waiting = true
		if got := spoken(t, "auswahltexte", "page", view{Lang: lang, Data: search}); bookWords.MatchString(got) {
			t.Errorf("%s search of lyrics: %q", code, bookWords.FindString(got))
		}
		loud := loudData{Run: albumcare.LoudRun{Writing: true, Total: 14}}
		if got := spoken(t, "lautheit", "page", view{Lang: lang, Data: loud}); bookWords.MatchString(got) {
			t.Errorf("%s loudness: %q", code, bookWords.FindString(got))
		}

		for _, run := range []bookcare.Fixing{
			{Kind: model.BookHintFolder, Running: true, Total: 14},
			{Kind: model.BookHintDesc, Total: 14, Done: 2},
			{Kind: model.BookHintFolder, Total: 14, Done: 2, Back: true},
		} {
			data := struct {
				Library string
				Back    backData
				Fix     bookcare.Fixing
			}{Library: "Novels", Fix: run}
			if got := spoken(t, "buchwartung", "care-run", []any{lang, data}); musicWords.MatchString(got) {
				t.Errorf("%s books %+v: %q", code, run, musicWords.FindString(got))
			}
		}
	}
}
