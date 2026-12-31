package web_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

func TestStatsPage(t *testing.T) {
	server := site(t)
	code, body := get(t, server, "/auswertung", "de")
	if code != http.StatusOK {
		t.Fatalf("/auswertung: %d", code)
	}
	for _, want := range []string{"<b>2</b><span>Alben</span>", "<b>0 min</b>", "Alben je Format", ">FLAC</span>",
		`href="/bibliothek?jahrzehnt=1990">1990er</a>`, `href="/bibliothek?jahrzehnt=-1">ohne Jahr</a>`,
		"Kein Album nennt ein Genre.", `data-tip="FLAC · 1 Alben (50 %)"`, "Zuwachs je Monat", "Zustand der Sammlung",
		"/static/kante/shrippen.js", "data-own-lang"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}

	if _, body := get(t, server, "/bibliothek", "en"); !strings.Contains(body, `href="/auswertung">Statistics</a>`) {
		t.Error("the library does not link to the statistics")
	}
	if code, _ := get(t, server, "/static/kante/shrippen.js", ""); code != http.StatusOK {
		t.Errorf("shrippen.js: %d", code)
	}
}

// Without a single date there is nothing to draw: an empty frame looks broken.
func TestStatsUndated(t *testing.T) {
	holds(t, albumOf(t, "Ann", track(1, "Tide", "Ann", nil)), "/auswertung", "Ohne Aufnahmedatum: 1 Alben", "!stats-growth")

	for added, want := range map[time.Time]string{
		time.Now():                   `class="chart-axis"`,
		time.Now().AddDate(-9, 0, 0): "Im gezeigten Zeitraum kam nichts dazu.",
	} {
		d := testkit.Database(t)
		if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Title: "Fog"}}}); err != nil {
			t.Fatal(err)
		}
		if err := repos.NewAlbums(d).Note([]model.Note{{Folder: "Ann/Fog", Added: added}}); err != nil {
			t.Fatal(err)
		}
		if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Bo/Sea", Title: "Sea"}}}); err != nil {
			t.Fatal(err) // without a date: the sentence stays
		}
		holds(t, serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t))), "/auswertung", want)
	}
}
