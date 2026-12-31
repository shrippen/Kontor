package web_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// tagged gives fog other tags and has them read.
func (a arrivals) tagged(t *testing.T, tags model.Tags) {
	t.Helper()
	testkit.Audio(t, filepath.Join(a.inbox, fogArrival, "b.m4b"), tags)
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func sameBook(a, b model.Book) bool {
	a.Length, b.Length = 0, 0
	return reflect.DeepEqual(a, b)
}

// Tags as other programs leave them, in each field, and a page nobody changed:
// preview, m4b, text files and shelf have what the fields showed.
func TestArrivalUgly(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.tagged(t, model.Tags{"ALBUM": {" Fog  at\tsea\r\nII\x01 "}, "ARTIST": {"Ann  Lee ; Cy\tLong"}, "COMPOSER": {"Bob \x02 Ray;  Eve"}, "SERIES": {"Bad  Weather\t #2"},
		"SERIES-PART": {" 2 \t.5"}, "DATE": {"2001-02-03"}, "ASIN": {" b00000000x "}, "LANGUAGE": {"ger  man"}, "COMMENT": {"\r\nOne \x03\r\rtwo.\r\n"}})
	form := a.window(t)
	for name, want := range map[string]string{"titel": "Fog at sea II", "autoren": "Ann Lee; Cy Long", "sprecher": "Bob Ray; Eve", "reihe": "Bad Weather",
		"teil": "2 .5", "jahr": "2001", "asin": "B00000000X", "sprache": "ger man", "beschreibung": "One\r\n\r\ntwo."} {
		if form.Get(name) != want {
			t.Errorf("the page shows %s %q", name, form.Get(name))
		}
	}
	if status := post(t, a.server, "/eingang/hoerbuch/vorschau", form, "same-origin"); status != http.StatusSeeOther {
		t.Fatalf("preview: %d", status)
	}
	found := a.idle(fogArrival)
	if found.Change == nil {
		t.Fatal(found.Failed)
	}
	const folder = "Ann Lee, Cy Long/Fog at sea II"
	if to := found.Change.Steps[0].To.Rel; to != folder+"/Fog at sea II.m4b" {
		t.Errorf("it goes to %q", to)
	}
	if found.Draft != nil {
		t.Errorf("a draft of nothing entered: %+v", *found.Draft)
	}

	form = a.window(t)
	form.Set("change", strconv.FormatInt(found.Change.ID, 10))
	if status, to := postLocation(t, a.server, "/eingang/hoerbuch/einlagern", form); status != http.StatusSeeOther || to != "/eingang" {
		t.Fatalf("store: %d %s", status, to)
	}
	a.idle(fogArrival)
	a.storedAs(t, folder, model.Book{Title: "Fog at sea II", Authors: []string{"Ann Lee", "Cy Long"}, Narrators: []string{"Bob Ray", "Eve"}, Series: []model.BookSeries{{Name: "Bad Weather", Part: "2 .5"}},
		Date: "2001", ASIN: "B00000000X", Language: "ger man", Description: "One\n\ntwo."})
}

// storedAs checks what the files and the shelf say of a book taken in.
func (a arrivals) storedAs(t *testing.T, folder string, want model.Book) {
	t.Helper()
	read, err := scan.Read(a.novels, model.Place{Root: model.RootLibrary, Rel: folder}, []model.File{{Name: want.Title + ".m4b"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.ReadBook(read.Tracks[0].Tags); !sameBook(got, want) {
		t.Errorf("the m4b says %+v", got)
	}
	for name, text := range map[string]string{"desc.txt": want.Description + "\n", "reader.txt": strings.Join(want.Narrators, "; ") + "\n"} {
		if data, err := os.ReadFile(filepath.Join(a.novels[model.RootLibrary], folder, name)); err != nil || string(data) != text {
			t.Errorf("%s: %q, %v", name, data, err)
		}
	}
	if _, err := a.books.Scan(context.Background(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	shelf, err := a.books.Book("Novels & Plays", folder)
	if err != nil || !sameBook(shelf.Book, want) {
		t.Errorf("the shelf says %+v, %v", shelf.Book, err)
	}
}

// Deleting the sign for an unreadable byte is a change.
func TestArrivalBadByte(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	a.tagged(t, model.Tags{"ALBUM": {"Fog\ufffd"}, "ARTIST": {"Ann"}})
	form := a.window(t)
	form.Set("titel", "Fog")
	a.send(t, "suchen", form)
	if got := a.wanted(t).Title; got != "Fog" {
		t.Errorf("%q", got)
	}
}

// What another window entered since goes before what this one has marked, and
// the page says so.
func TestArrivalTakeNewer(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	form := a.window(t)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	old, other := a.window(t), a.window(t)
	other.Set("sprecher", "Di Roe")
	a.send(t, "speichern", other)
	old.Set("angebot", "B000000002")
	to := a.send(t, "uebernehmen", old)
	if got := a.wanted(t); strings.Join(got.Narrators, ";") != "Di Roe" || got.Date != "2021" {
		t.Errorf("narrators %q, year %q", got.Narrators, got.Date)
	}
	a.page(t, to, "inzwischen", "so geblieben: Sprecher.")
}

// "Take in" where there is no preview any more does not speak of another one.
func TestArrivalNoPreview(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	form := a.window(t)
	form.Set("change", "1")
	_, body := postBody(t, a.server, "/eingang/hoerbuch/einlagern", form)
	if strings.Contains(body, "eine andere Vorschau") || !strings.Contains(body, "keine Vorschau mehr") {
		t.Error("not told that there is none")
	}
}

// A book that leaves the inbox, or is stuck halfway, takes no more entries:
// what is typed there would be lost.
func TestArrivalLocked(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.send(t, "vorschau", fogForm())
	found := a.idle(fogArrival)
	if strings.Contains(a.page(t, arrivalAt("", fogArrival), "Einlagern"), " disabled") {
		t.Error("locked before")
	}
	if _, err := a.db.Exec("UPDATE changes SET state = ? WHERE id = ?", model.StateStuck, found.Change.ID); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(a.page(t, arrivalAt("", fogArrival), "noch nicht zu Ende"), " disabled"); n != 11 {
		t.Errorf("%d fields locked", n)
	}
}

// A page opened before the book was taken in says that what was typed in it is
// not kept.
func TestArrivalLateTyped(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.send(t, "vorschau", fogForm())
	found := a.idle(fogArrival)
	old := a.window(t)
	if _, err := a.db.Exec("UPDATE changes SET state = ? WHERE id = ?", model.StateStuck, found.Change.ID); err != nil {
		t.Fatal(err)
	}
	const lost = "ist nicht gespeichert"
	for _, button := range []string{"vorschau", "speichern", "einlagern"} {
		old.Set("change", strconv.FormatInt(found.Change.ID, 10))
		if _, body := postBody(t, a.server, "/eingang/hoerbuch/"+button, old); strings.Contains(body, lost) {
			t.Errorf("%s: nothing was typed", button)
		}
	}
	old.Set("beschreibung", "Typed late.")
	for _, button := range []string{"vorschau", "speichern", "einlagern"} {
		status, body := postBody(t, a.server, "/eingang/hoerbuch/"+button, old)
		if status != http.StatusConflict || !strings.Contains(body, lost) {
			t.Errorf("%s: %d, not told that it is lost", button, status)
		}
	}
}

// Sent twice, a choice is done, cover included: the page does not say that
// nothing was taken.
func TestArrivalTakenTwice(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	shop.book.Cover, shop.cover = "https://m.example/f.jpg", testkit.Cover(t)
	form := a.window(t)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	form = a.window(t)
	form.Set("angebot", "B000000002")
	form.Set("aus.cover", "audible")
	a.send(t, "uebernehmen", form)
	status, body := postBody(t, a.server, "/eingang/hoerbuch/uebernehmen", form)
	if status != http.StatusConflict || strings.Contains(body, "Übernommen ist nichts") || !strings.Contains(body, "Diese Auswahl ist erledigt") {
		t.Errorf("%d, not told that it is done", status)
	}
	if got := a.wanted(t); got.Cover == "" || got.Date != "2021" {
		t.Errorf("%+v", got)
	}
}

// A series that ends in a number and another part would be two numbers: the
// page says why there is no preview. A year of zeros is none.
func TestArrivalOddFields(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	form := fogForm()
	form.Set("reihe", "Rain #2")
	form.Set("teil", "3")
	if status, body := postBody(t, a.server, "/eingang/hoerbuch/vorschau", form); status != http.StatusBadRequest || !strings.Contains(body, "endet auf eine andere Nummer") {
		t.Errorf("two numbers: %d", status)
	}
	form.Set("teil", "2")
	form.Set("jahr", "0000")
	if status := post(t, a.server, "/eingang/hoerbuch/vorschau", form, "same-origin"); status != http.StatusBadRequest {
		t.Errorf("year 0000: %d", status)
	}
}

// A part with a semicolon would read as two parts in the tags: no preview. A
// series with one is written with a comma instead.
func TestArrivalPartList(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	form := fogForm()
	form.Set("teil", "1;7")
	if status, body := postBody(t, a.server, "/eingang/hoerbuch/vorschau", form); status != http.StatusBadRequest || !strings.Contains(body, "Trag einen Teil ohne Semikolon ein") {
		t.Errorf("a list as part: %d", status)
	}
}
