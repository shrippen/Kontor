package web_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/health"
)

// stuckNote has the service of a test report a change that is not over.
const stuckNote = "test-stuck"

// healths holds the service on health of each server.
var healths = map[*httptest.Server]*health.Service{}

// healthAs changes what the service on health of a test is made of, before the
// next server of the test is built.
var healthAs = map[*testing.T]func(*health.Parts){}

// healthOf is the service on health of a test: the library, the trash and the
// database's folder, with no backup yet.
func healthOf(t *testing.T, d *sql.DB, folders files.Folders, wire func(*health.Parts)) *health.Service {
	t.Helper()
	store := repos.NewHealth(d)
	parts := health.Parts{
		Store: store,
		Places: []health.Place{
			{Kind: health.KindLibrary, Path: folders[model.RootLibrary]},
			{Kind: health.KindTrash, Path: folders[model.RootTrash]},
			{Kind: health.KindBackup, Path: folders[model.RootLibrary] + "-gone"},
		},
		Outside: []model.OutsideService{model.ServiceMusicBrainz, model.ServiceNavidrome},
		From: health.Sources{
			Shut: func(string) (model.Shut, error) { return model.Shut{"Ann"}, nil },
			Damaged: func() (map[string][]model.Damaged, error) {
				return map[string][]model.Damaged{"Ann/Fog": {{File: "1.flac"}}}, nil
			},
			// Only once a test says so: the other pages count without it.
			NotOver: func() (model.NotOver, error) {
				count, _, err := store.Note(stuckNote)
				return model.NotOver{Count: int(count), Oldest: 7}, err
			},
			Trash:    func(context.Context, string) (int64, int, error) { return 0, 1, nil },
			Failed:   func() (map[string]model.NotOver, error) { return nil, nil },
			Backup:   func() (time.Time, error) { return time.Time{}, nil },
			Happened: func(time.Time, time.Time) (model.Happened, error) { return model.Happened{}, nil },
		},
	}
	wire(&parts)
	if change := healthAs[t]; change != nil {
		change(&parts)
	}
	return health.New(parts)
}

// The page says whether a report is sent and shows the next one.
func TestHealthReport(t *testing.T) {
	server := site(t)
	if _, body := get(t, server, "/gesundheit", "de"); !strings.Contains(body, "unter „Zeiten und Berichte“") {
		t.Error("off is not told")
	}

	keep(t, healthAs, t, func(p *health.Parts) { p.Every = model.ReportWeekly })
	server = site(t)
	_, body := get(t, server, "/gesundheit", "de")
	for _, want := range []string{"fehlt die Adresse für Nachrichten", "montags um 8 Uhr", "Nichts zu melden", "noch nie"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}

	keep(t, healthAs, t, func(p *health.Parts) {
		p.Every = model.ReportWeekly
		p.Send = func(context.Context, string, string) error { return nil }
		p.From.Happened = func(time.Time, time.Time) (model.Happened, error) {
			return model.Happened{Albums: []string{"Ann – <Fog>"}}, nil
		}
	})
	server = site(t)
	_, body = get(t, server, "/gesundheit", "en")
	if !strings.Contains(body, "Kontor: Wochenbericht") || !strings.Contains(body, "- Ann – &lt;Fog&gt;") || strings.Contains(body, "fehlt die Adresse für Nachrichten") {
		t.Error("no preview")
	}
}

// lastMonth is a day the health page still shows: days a year old are dropped.
func lastMonth() time.Time { return time.Now().AddDate(0, 0, -30) }

// A measured collection is shown with its warnings, chart and services; the
// menu and the maintenance lead there.
func TestHealthPage(t *testing.T) {
	server := site(t)
	d, service := databases[server], healths[server]
	code, body := get(t, server, "/gesundheit", "de")
	if code != http.StatusOK || !strings.Contains(body, "Kontor misst gerade") {
		t.Fatalf("unmeasured: %d", code)
	}

	store, measured := repos.NewHealth(d), lastMonth()
	if err := store.SetNote(stuckNote, 1); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"free:library", "trash:trash"} {
		if err := store.SetDay(name, measured.Format(model.DateFormat), 3_000_000); err != nil {
			t.Fatal(err)
		}
	}
	// The count of today goes on beside the page; it writes the same.
	if err := store.SetNote("shut:trash", 1); err != nil {
		t.Fatal(err)
	}
	if err := service.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	service.Scanned(model.HealthScan{Items: 2, Read: 1}, errors.New("disk gone"))
	service.Heard(model.ServiceMusicBrainz, model.OutsideStatus, http.StatusServiceUnavailable)
	service.Heard(model.ServiceNavidrome, model.OutsideAnswered, 0)

	_, body = get(t, server, "/gesundheit", "de")
	for _, want := range []string{"Originale: nicht vorhanden", `class="line s1"`, "data-labels=\"" + measured.Format("02.01.2006") + "|", "Freier Platz je Tag",
		"disk gone", "Antwort 503", "MusicBrainz", `href="/verlauf/7"`, `href="/wartung?art=damaged#liste"`, "noch nie", "Gesperrt",
		"Nicht gelesen, keine Rechte: 1 Ordner"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(body, "%!") {
		t.Error("a text is badly filled")
	}

	if _, body := get(t, server, "/wartung", "en"); !strings.Contains(body, `href="/gesundheit">Health<small>`) {
		t.Error("the maintenance does not lead to the page with its number")
	}
}
