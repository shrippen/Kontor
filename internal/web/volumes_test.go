package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/audible"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/services/volumes"
	"kontor/internal/testkit"
)

// series is Audible with a made-up series; nil fails as a busy one.
type series map[*sql.DB][]model.ShopVolume

var audibleOf = series{}

type shopOf struct{ d *sql.DB }

// shelfOf and rowsOf are what Audible says of the books and of each series,
// where a test has more than the one series.
var (
	shelfOf = map[*sql.DB][]model.ShopBook{}
	rowsOf  = map[*sql.DB]map[string][]model.ShopVolume{}
)

func (s shopOf) Books(context.Context, []string, string) ([]model.ShopBook, error) {
	if books := shelfOf[s.d]; books != nil {
		return books, nil
	}
	if audibleOf[s.d] == nil {
		return nil, fmt.Errorf("audible series: %w", audible.ErrBusy)
	}
	return []model.ShopBook{{ASIN: "A000000001", Language: "german", Series: []model.ShopSeries{{ASIN: "S1", Name: "Water", Part: "1"}}}}, nil
}

func (s shopOf) Volumes(_ context.Context, series, _ string) ([]model.ShopVolume, error) {
	if rows := rowsOf[s.d]; rows != nil {
		return rows[series], nil
	}
	return audibleOf[s.d], nil
}

func volumesOf(t *testing.T, d *sql.DB) *volumes.Service {
	t.Helper()
	libraries := map[string]volumes.Library{}
	for name := range bookFolders[d] {
		libraries[name] = volumes.Library{Books: repos.NewBooks(d, name), Shop: "de"}
	}
	return volumes.New(volumes.Parts{Store: repos.NewVolumes(d), Libraries: libraries, Waiting: repos.NewWaitingBooks(d),
		Catalogue: shopOf{d}, Queue: runQueue(t)})
}

func TestSeriesVolumes(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"Novels": testkit.Folders(t)})
	novels := repos.NewBooks(d, "Novels")
	for folder, part := range map[string]string{"Ann/One": "1", "Ann/Two": "2"} {
		asin := map[string]string{"1": "A000000001"}[part]
		if err := novels.Put(model.BookEntry{Folder: folder, Format: "m4b", Audio: 1,
			Book: model.Book{Title: folder, ASIN: asin, Series: []model.BookSeries{{Name: "Water", Part: part}}}}); err != nil {
			t.Fatal(err)
		}
	}
	later := time.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	edition := func(asin, part, date string) model.ShopVolume {
		return model.ShopVolume{ASIN: asin, Title: "Sea " + part, Part: part, Language: "german", Date: date, URL: "https://www.audible.de/pd/" + asin}
	}
	found := []model.ShopVolume{edition("A000000001", "1", "2020-01-01"), edition("A000000002", "2", "2020-01-01"),
		edition("A000000003", "3", "2020-01-01"), edition("A000000004", "4", later), edition("A000000005", "1-3", "2021-01-01")}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	shows, form := visit(t, server)
	const list, book, asks = "/hoerbuecher/Novels?ansicht=reihe", "/hoerbuecher/Novels/buch/Ann/One", "/hoerbuecher/Novels/reihen"

	if body := shows(list, "Bände erfragen", "Alle Reihen bei Audible erfragen"); strings.Contains(body, "audible.de/pd/") {
		t.Error("asked by itself")
	}

	// Audible is busy: the page says so in the owner's words.
	form(asks, url.Values{"reihe": {"Water"}}, http.StatusSeeOther)
	await(t, server, list, "Audible ist gerade ausgelastet")

	audibleOf[d] = found
	t.Cleanup(func() { delete(audibleOf, d) })
	form(asks, url.Values{"zurueck": {"ansicht=reihe"}}, http.StatusSeeOther)
	await(t, server, list, "2 von 3")
	shows(list, `<a href="https://www.audible.de/pd/A000000003" rel="noreferrer" title="Sea 3">Band 3 fehlt</a>`, "Band 4 am ",
		"Sammelbände und ohne Nummer", "Neu fragen")
	shows(book, "Weitere Bände: Water", "2 von 3", "Band 3 fehlt", "/pd/A000000005")
	form(asks, url.Values{"reihe": {"Water"}, "buch": {"Ann/One"}}, http.StatusSeeOther)
	form("/hoerbuecher/Nothing/reihen", url.Values{"reihe": {"Water"}}, http.StatusNotFound)
}

// await reloads a page until Kontor asks no more and it shows want.
func await(t *testing.T, server *httptest.Server, path, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, body := get(t, server, path, "de")
		if strings.Contains(body, want) && !strings.Contains(body, "data-await") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: no %q\n%s", path, want, body)
		}
	}
}

// Audible parts some series of the shelf into several: each is counted.
func TestSeveralShopSeries(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"Novels": testkit.Folders(t)})
	novels := repos.NewBooks(d, "Novels")
	for folder, part := range map[string]string{"Ann/5": "5", "Ann/6": "6", "Ann/55": "55"} {
		if err := novels.Put(model.BookEntry{Folder: folder, Format: "m4b", Audio: 1,
			Book: model.Book{Title: folder, ASIN: "A0000000" + part, Series: []model.BookSeries{{Name: "Water", Part: part}}}}); err != nil {
			t.Fatal(err)
		}
	}
	edition := func(part string) model.ShopVolume {
		return model.ShopVolume{ASIN: "A0000000" + part, Title: "Sea " + part, Part: part, Language: "german", Date: "2020-01-01", URL: "https://www.audible.de/pd/" + part}
	}
	in := func(asin, series, name string) model.ShopBook {
		return model.ShopBook{ASIN: asin, Language: "german", Series: []model.ShopSeries{{ASIN: series, Name: name}, {ASIN: "ALL", Name: "Fives"}}}
	}
	// "Fives" holds only two of the books and is part of the first: nothing of it shows.
	shelfOf[d] = []model.ShopBook{in("A00000005", "C1", "Water: Ebb"), in("A00000006", "C1", "Water: Ebb"),
		{ASIN: "A000000055", Language: "german", Series: []model.ShopSeries{{ASIN: "C2", Name: "Water: Flood"}}}}
	audibleOf[d] = []model.ShopVolume{}
	rowsOf[d] = map[string][]model.ShopVolume{
		"C1":  {edition("5"), edition("6")},
		"ALL": {edition("5"), edition("6"), edition("7")},
		"C2":  {edition("55"), edition("57")},
	}
	t.Cleanup(func() { delete(shelfOf, d); delete(audibleOf, d); delete(rowsOf, d) })
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	_, form := visit(t, server)

	const list = "/hoerbuecher/Novels?ansicht=reihe"
	form("/hoerbuecher/Novels/reihen", url.Values{"reihe": {"Water"}}, http.StatusSeeOther)
	await(t, server, list, "Band 57 fehlt")
	_, body := get(t, server, list, "de")
	if !strings.Contains(body, "Water: Ebb") || !strings.Contains(body, "Water: Flood") || strings.Contains(body, "Band 7 ") {
		t.Error(body)
	}
}
