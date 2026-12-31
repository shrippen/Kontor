package web

import (
	"regexp"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/concerts"
	"kontor/internal/services/discover"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
	"kontor/internal/services/volumes"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
)

// A page has something to wait for only while it is waited for.
func TestAwaitOnlyWhileRunning(t *testing.T) {
	pages := parse()
	for _, c := range []struct {
		page     string
		waits    int
		on, idle any
	}{
		{"entdecken", 1, discoverData{Overview: discover.Overview{On: true, Searching: true}}, discoverData{Overview: discover.Overview{On: true}}},
		{"konzerte", 1, concertsData{Overview: concerts.Overview{On: true, Searching: true}}, concertsData{Overview: concerts.Overview{On: true}}},
		{"beobachtet", 1, watchedData{Search: watch.Search{Waiting: true}}, watchedData{}},
		{"beobachtet", 1, watchedData{Watched: []watchedRow{{Profile: watch.Profile{Asking: true}}}}, watchedData{Watched: []watchedRow{{}}}},
		{"diskografie", 1, discographyData{Discography: watch.Discography{Asking: true}}, discographyData{}},
		{"kuenstler", 1, artistData{Discography: watch.Discography{ID: "a", Asking: true}}, artistData{Discography: watch.Discography{ID: "a"}}},
		{"abgleich", 1, compareData{Comparison: library.Comparison{Waiting: true}}, compareData{}},
		{"tags", 1, editData{Edit: library.Edit{Waiting: true}}, editData{}},
		{"auswahltags", 1, manyFormData{Can: true, Reading: true}, manyFormData{Can: true}},
		{"eintragen", 3, entryData{Page: waiting.Page{Working: true, Checking: true, Asking: true, There: true}}, entryData{Page: waiting.Page{There: true}}},
		{"endungen", 1, endingData{Ending: library.Ending{Waiting: true}}, endingData{}},
		{"zuordnen", 1, pairingView{PairView: inbox.PairView{State: inbox.PairReading}}, pairingView{PairView: inbox.PairView{State: inbox.PairNone}}},
		{"schreibweisen", 1, spellingsData{Reading: true}, spellingsData{}},
		{"regeln", 1, rulesData{Counting: true}, rulesData{}},
		{"papierkorb", 1, trashData{TrashList: history.TrashList{Counting: true}}, trashData{}},
		// A count that failed is not waited for.
		{"papierkorb", 1, trashData{TrashList: history.TrashList{Counting: true}}, trashData{TrashList: history.TrashList{Counting: true, Failed: "no"}}},
		{"bilder", 1, pictureData{Choice: library.Choice{Looking: true}}, pictureData{}},
		{"bilder", 1, pictureData{Choice: library.Choice{Writing: true}}, pictureData{}},
		// A change that waits or runs, on its page and in the list.
		{"aenderung", 1, waitingChange(history.Entry{Waiting: true}), waitingChange(history.Entry{})},
		{"aenderung", 1, waitingChange(history.Entry{Change: model.Change{State: model.StateRunning}}), waitingChange(history.Entry{Change: model.Change{State: model.StateRunning, Cut: true}})},
		{"verlauf", 1, listedRows(history.Line{Entry: history.Entry{Waiting: true}}), listedRows(history.Line{})},
		{"verlauf", 1, listedRows(history.Line{Entry: history.Entry{Change: model.Change{State: model.StateReverting}}}), listedRows(history.Line{})},
		{"verlauf", 1, listedRows(history.Line{Run: &history.Run{BatchSum: model.BatchSum{Busy: 1}}}), listedRows(history.Line{Run: &history.Run{}})},
	} {
		for _, state := range []struct {
			data  any
			waits int
		}{{c.on, c.waits}, {c.idle, 0}} {
			data, want := state.data, state.waits
			var out strings.Builder
			if err := pages[c.page].ExecuteTemplate(&out, "page", view{Lang: i18n.German, Data: data}); err != nil {
				t.Fatalf("%s: %v", c.page, err)
			}
			if got := strings.Count(out.String(), ` data-await="`); got != want {
				t.Errorf("%s with %+v: %d waits, want %d", c.page, data, got, want)
			}
			if script := strings.Contains(out.String(), "/static/await.js"); script != (want > 0) {
				t.Errorf("%s with %+v: script %v", c.page, data, script)
			}
		}
	}
}

func waitingChange(e history.Entry) changeData {
	e.ID = 7
	return changeData{historyRow: historyRow{Line: history.Line{Entry: e}}}
}

func listedRows(line history.Line) historyData {
	return historyData{Days: days([]historyRow{{Line: line}})}
}

// Each fold of a list is told apart from the others, so that a page renewed
// opens those that were open.
func TestAwaitFoldsToldApart(t *testing.T) {
	pages := parse()
	found := func(name string) lyrics.Row {
		return lyrics.Row{Track: model.TrackRow{Name: name}, Found: &lyrics.Found{Lyric: model.Lyric{Text: "words"}}}
	}
	trashed := func(id int64) trashItem {
		return trashItem{Row: historyRow{Line: history.Line{Entry: history.Entry{Change: model.Change{ID: id}}}}}
	}
	for _, c := range []struct {
		page string
		data any
		want []string
	}{
		{"liedtexte", lyricsData{Found: []lyrics.Row{found("a.flac"), found("b.flac")}}, []string{`data-row="a.flac"`, `data-row="b.flac"`}},
		{"papierkorb", trashData{TrashList: history.TrashList{Total: 2, Bins: []history.TrashBin{{Dir: "/a"}, {Dir: "/b"}}}, Items: []trashItem{trashed(1), trashed(2)}},
			[]string{`data-row="1"`, `data-row="2"`, `<li data-row="/a">`, `<li data-row="/b">`}},
	} {
		var out strings.Builder
		if err := pages[c.page].ExecuteTemplate(&out, "page", view{Lang: i18n.German, Data: c.data}); err != nil {
			t.Fatalf("%s: %v", c.page, err)
		}
		for _, want := range c.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s: no %s", c.page, want)
			}
		}
	}
}

// Series on one page, and what Audible parts one into, fold by themselves.
func TestAwaitVolumesToldApart(t *testing.T) {
	bundle := []model.ShopVolume{{Title: "All", Part: "1-3"}}
	many := make([]model.ShopVolume, 7) // more than are told in the line
	state := volumes.State{Known: true, Rows: []model.SeriesState{{Name: "Ebb", Missing: many, Bundles: bundle}, {Name: "Flood", Missing: many, Bundles: bundle}}}
	keys := map[string]bool{}
	for _, series := range []string{"Water", "Fire"} {
		var out strings.Builder
		if err := parse()["buecher"].ExecuteTemplate(&out, "volumes", []any{i18n.German, state, "Novels", series, "", ""}); err != nil {
			t.Fatal(err)
		}
		for _, found := range regexp.MustCompile(`<details data-row="([^"]+)"`).FindAllStringSubmatch(out.String(), -1) {
			keys[found[1]] = true
		}
	}
	if len(keys) != 8 {
		t.Errorf("8 folds, told apart: %v", keys)
	}
}

// The tab of an album with its history waits like the history.
func TestAlbumHistoryAwaits(t *testing.T) {
	waiting := history.Line{Entry: history.Entry{Change: model.Change{ID: 7}, Waiting: true}}
	var out strings.Builder
	if err := parse()["album"].ExecuteTemplate(&out, "page", view{Lang: i18n.German, Data: albumData{Tab: "verlauf", History: listedRows(waiting).Days}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-await="7"`, "/static/await.js"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %s in\n%s", want, out.String())
		}
	}
}
