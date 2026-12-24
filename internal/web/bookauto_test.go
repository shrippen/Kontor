package web_test

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

// Why a book is not taken in by itself is one label in the list; its page adds what
// went wrong.
func TestArrivalHeld(t *testing.T) {
	a := newArrivals(t)
	held := func(auto model.BookAuto) {
		t.Helper()
		err := repos.NewWaitingBooks(a.db).Change(fogArrival, func(book *model.WaitingBook) error { book.Auto = &auto; return nil })
		if err != nil {
			t.Fatal(err)
		}
	}
	for why, label := range map[model.BookHeld]string{
		model.HeldTried: "schon versucht", model.HeldFolders: "Ordner prüfen", model.HeldASIN: "ASIN fehlt", model.HeldASINs: "ASIN passt nicht", model.HeldTags: "Tags reichen nicht",
		model.HeldTwin: "vielleicht doppelt", model.HeldOwner: "von dir begonnen", model.HeldUnread: "nicht alles gelesen", model.HeldLibrary: "Bibliothek gesperrt", model.HeldScan: "wartet auf Einlesen", model.HeldCare: "siehe Wartung", model.HeldName: "siehe Wartung", model.HeldAuthor: "siehe Wartung", model.HeldAsk: "Länge wird geprüft",
		model.HeldAway: "Audible antwortet nicht", model.HeldUnknown: "Länge unbekannt", model.HeldLength: "Länge weicht ab",
		model.HeldBusy: "Audible ausgelastet", model.HeldAnswer: "Antwort passt nicht",
		model.HeldMoving: "ändert sich noch", model.HeldRetry: "klappt gerade nicht",
		model.HeldPlace: "Zielordner belegt", model.HeldFailed: "hat nicht geklappt",
	} {
		held(model.BookAuto{Held: why})
		a.page(t, "/eingang", `<span class="pill">`+label+`</span>`)
		a.page(t, arrivalAt("", fogArrival), "Noch nicht eingelagert: "+label)
	}
	held(model.BookAuto{Held: model.HeldFailed, Flaw: "no <room>"})
	a.page(t, arrivalAt("", fogArrival), "<code>no &lt;room&gt;</code>")

	held(model.BookAuto{Held: model.HeldCare, Flaw: "Romane: Eve"})
	a.page(t, arrivalAt("", fogArrival), "<code>Romane: Eve</code>. Kontor kann hier gerade eine Datei nicht lesen")

	held(model.BookAuto{Held: model.HeldShown})
	if body := a.page(t, arrivalAt("", fogArrival)); strings.Contains(body, "Noch nicht eingelagert") {
		t.Error("a label for what the page shows anyway")
	}
}

// Upkeep names the books that hold the whole inbox, and what to do; it never says that
// there is nothing to do.
func TestCareBlocks(t *testing.T) {
	a := arrivalsBy(t, "$title/$title")
	a.serve(t)
	const shelf = "Novels & Plays"
	care := "/hoerbuecher/" + url.PathEscape(shelf) + "/wartung"
	scanned := func(tags model.Tags) {
		t.Helper()
		file := filepath.Join(a.novels[model.RootLibrary], "Rain/Rain.m4b")
		testkit.Audio(t, file, tags)
		testkit.Pictures(t, file, 1)
		if _, err := a.books.Scan(t.Context(), shelf, func(look func() error) error { return look() }); err != nil {
			t.Fatal(err)
		}
	}

	scanned(model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})
	a.page(t, care, "nichts zu tun")
	if body := a.page(t, "/wartung", `class="empty`); strings.Contains(body, "Hörbücher (") {
		t.Error("something to do for a clear book")
	}

	scanned(model.Tags{"ALBUM": {"Rain"}, "ASIN": {"a number"}})
	if body := a.page(t, care, "lagert Kontor aus dem Eingang nichts", ">Rain</a>. Niemand weiß, von wem"); strings.Contains(body, "nichts zu tun") {
		t.Error("nothing to do, says its page")
	}
	if body := a.page(t, "/wartung", "Hörbücher (1)"); strings.Contains(body, `class="empty`) {
		t.Error("nothing to do, says upkeep")
	}
}

// Loose files beside a folder are told in the list, and taking them in asks first.
func TestArrivalBeside(t *testing.T) {
	a := newArrivals(t)
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: quickJoiner{t}})
	a.serve(t)
	testkit.Audio(t, filepath.Join(a.inbox, heap, "Sea/1.mp3"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	a.add(t, "1.mp3", "Fog", "Ann")
	button := a.preview(t)
	a.page(t, "/eingang", "mehrere Bücher?")
	page := a.page(t, arrivalAt("", heap), "neben Unterordnern, die nicht wie CDs heißen", "Sea/1.mp3")
	if strings.Contains(page, "verschiedene Alben oder Autoren") || strings.Contains(page, "in mehreren Unterordnern") {
		t.Error("told twice, or for the wrong reason")
	}
	if _, body := postBody(t, a.server, "/eingang/hoerbuch/einlagern", button); !strings.Contains(body, "Als ein einziges Buch einlagern?") {
		t.Error("not asked")
	}
}
