package web_test

import (
	"cmp"
	"errors"
	"fmt"
	"html"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

const calm = "Nichts davon eilt"

// A book that holds the inbox is not told as nothing urgent, also on the page
// of the music, which leads to it.
func TestCalmBooksHold(t *testing.T) {
	const shelf = "Novels & Plays"
	care := "/hoerbuecher/" + url.PathEscape(shelf) + "/wartung"
	a := arrivalsBy(t, "$title/$title")
	a.serve(t)
	testkit.Audio(t, filepath.Join(a.novels[model.RootLibrary], "Rain/Rain.m4b"), model.Tags{"ALBUM": {"Rain"}, "ASIN": {"a number"}})
	if _, err := a.books.Scan(t.Context(), shelf, func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/wartung", care} {
		body := html.UnescapeString(a.page(t, path, "Wartung"))
		if strings.Contains(body, calm) || !strings.Contains(body, care+`#grund">`) {
			t.Errorf("%s: calm, or no link to what holds up\n%s", path, body)
		}
	}
	if body := a.page(t, care, "Wartung"); !strings.Contains(body, `<section id="grund">`) {
		t.Error("the link leads nowhere")
	}
}

// A folder of the music nobody may look into holds up on the pages of the
// audiobooks too.
func TestCalmMusicShut(t *testing.T) {
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	musicRead(s)

	said := func(want bool) {
		t.Helper()
		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			if strings.Contains(body, calm) != want || strings.Contains(body, `href="/wartung#grund">Musik`) == want {
				t.Errorf("%s: calm should be %v\n%s", path, want, body)
			}
		}
	}
	said(true)
	if err := s.albums.SetShut(model.Shut{"Ann/Sea"}); err != nil {
		t.Fatal(err)
	}
	said(false)
}

// A library that could not be read is not told as nothing urgent: the page it
// leads to says what failed.
func TestCalmScanFailed(t *testing.T) {
	for _, c := range []struct {
		name, at, says string // says: in the section the link leads to
		fail           func(sides)
	}{
		{"music", "/wartung", "noch nicht ganz eingelesen", func(s sides) { s.read(errGone) }},
		{"books", carePage, "Kontor lagert nichts von selbst ein: wartet auf Einlesen", func(s sides) { s.readBooks(errGone) }},
	} {
		s, server := newSides(t)
		testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
		musicRead(s)
		c.fail(s)

		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			if strings.Contains(body, calm) || !strings.Contains(body, c.at+`#grund">`) {
				t.Errorf("%s, %s: calm, or no link to what holds up\n%s", c.name, path, body)
			}
		}
		_, body := get(t, server, c.at, "de")
		_, reasons, _ := strings.Cut(body, `<section id="grund">`)
		reasons, _, _ = strings.Cut(reasons, "</section>")
		if !strings.Contains(html.UnescapeString(reasons), c.says) || !strings.Contains(body, "Einlesen gescheitert:") || !strings.Contains(body, `>gone</code>`) {
			t.Errorf("%s: the link leads to no reason\n%s", c.name, body)
		}
	}
}

// That the music is not read whole stands in the open, once, however many
// albums are folded away below it.
func TestPartlyReadOpen(t *testing.T) {
	const want = `<p class="callout callout-warn" role="status">Die Musik ist noch nicht ganz eingelesen. Befunde können fehlen.</p>`
	for _, albums := range []int{1, 6} {
		s, server := newSides(t)
		for i := range albums {
			s.file(s.music, fmt.Sprintf("Ann/%d/1.flac", i), "broken")
		}
		musicRead(s)
		s.read(errGone)

		_, body := get(t, server, "/wartung", "de")
		if strings.Count(body, want) != 1 || strings.Count(body, "Die Musik ist noch nicht ganz eingelesen.") != 1 {
			t.Errorf("%d albums: not said once in the open\n%s", albums, body)
		}
	}
}

// A card of the advice names folders and files, which wrap however long their
// words are: the page stays as wide as a phone.
func TestAdviceCardsWrap(t *testing.T) {
	_, server := newSides(t)
	if _, css := get(t, server, "/static/kontor.css", "de"); !strings.Contains(css, ".detail-card>small{overflow-wrap:anywhere}") {
		t.Error("a long name makes the page wider than the phone")
	}
}

// So does why the last scan failed, below the bar on every page.
func TestScanStripWraps(t *testing.T) {
	_, server := newSides(t)
	_, css := get(t, server, "/static/kontor.css", "de")
	_, strip, _ := strings.Cut(css, ".scan-strip{")
	if rule, _, _ := strings.Cut(strip, "}"); !strings.Contains(rule, "overflow-wrap:anywhere") {
		t.Errorf("a long name makes the page wider than the phone: %q", rule)
	}
}

// A lane of the inbox nobody may look into is no calm either, with nothing waiting: the
// link leads to its name.
func TestCalmLaneShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s, server := newSides(t)
		testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
		musicRead(s)
		lane := filepath.Join(s.music[model.RootInbox], model.LaneAuto)
		if err := os.MkdirAll(lane, 0o755); err != nil {
			t.Fatal(err)
		}
		testkit.Close(t, lane)
		if err := inboxes[server].Pass(t.Context(), time.Now(), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			if strings.Contains(body, calm) || !strings.Contains(body, `href="/wartung#grund">Musik`) {
				t.Errorf("%s: calm, or no link to what holds up\n%s", path, body)
			}
		}
		_, body := get(t, server, "/wartung", "de")
		_, reasons, _ := strings.Cut(body, `<section id="grund">`)
		if !strings.Contains(reasons, "Kontor darf in auto nicht hineinsehen") {
			t.Errorf("the link leads to no reason\n%s", body)
		}
	})
}

// What failed is told on every page of the maintenance, by number and with the first reason,
// and while any did nothing is calm. A book the owner took over counts no more.
func TestFailingTold(t *testing.T) {
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	musicRead(s)
	waiting := repos.NewWaitingBooks(databases[server])
	look, err := waiting.Look()
	if err != nil {
		t.Fatal(err)
	}
	books := map[string]*model.BookAuto{}
	for i, auto := range []model.BookAuto{
		{Held: model.HeldRetry, Flaw: "no <b> room"}, {Held: model.HeldRetry, Flaw: "no <b> room"}, {Held: model.HeldRetry, Flaw: "ffmpeg cannot"},
		{Held: model.HeldTwin}, {Held: model.HeldRetry, Owner: true, Flaw: "his"},
	} {
		folder := fmt.Sprint("auto/Audiobooks/", i)
		books[folder] = &auto
		if _, err := waiting.Put(look, model.WaitingBook{Library: "Novels", BookEntry: model.BookEntry{Folder: folder}}, repos.DropPreview); err != nil {
			t.Fatal(err)
		}
	}

	const link = `<a href="/eingang#hoerbuecher">`
	for _, c := range []struct {
		over     string // the book the owner takes over
		says, en string // "" for calm
	}{
		{"", link + "3 Bücher klappen gerade nicht</a>, zum Beispiel: <code>no &lt;b&gt; room</code></p>", link + "3 books do not work now</a>, for example: <code>no &lt;b&gt; room</code></p>"},
		{"2", link + "2 Bücher klappen gerade nicht</a>, zum Beispiel: <code>no &lt;b&gt; room</code></p>", link + "2 books do not work now</a>"},
		{"0", link + "Ein Buch klappt gerade nicht</a>: <code>no &lt;b&gt; room</code></p>", link + "One book does not work now</a>"},
		{"1", "", ""},
	} {
		if c.over != "" {
			books["auto/Audiobooks/"+c.over].Owner = true
		}
		for folder, auto := range books {
			if err := waiting.Change(folder, func(book *model.WaitingBook) error { book.Auto = auto; return nil }); err != nil {
				t.Fatal(err)
			}
		}
		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			_, english := get(t, server, path, "en")
			if strings.Contains(body, calm) != (c.says == "") || strings.Contains(body, link) != (c.says != "") || !strings.Contains(body, c.says) || !strings.Contains(english, c.en) {
				t.Errorf("%s after %q is his: want %q\n%s", path, c.over, c.says, body)
			}
		}
	}
}

// A change of either side that goes back and is not back yet, or stuck, is not over: both
// pages count it, lead to the oldest, and are calm only once none is left. One on its way
// is no matter.
func TestCalmNotOver(t *testing.T) {
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	musicRead(s)
	log := repos.NewChanges(databases[server])
	for _, library := range []string{model.MusicLibrary, "Novels"} { // 1, 2
		if _, err := log.Of(library).Add(model.Change{Kind: model.ChangeImport, Folder: "Ann/Sea", State: model.StateRunning, Created: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}

	for _, c := range []struct {
		music, books model.ChangeState
		says, en     string // "" for calm
	}{
		{model.StateRunning, model.StateRunning, "", ""},
		{model.StateStuck, model.StateRunning, `1">Eine Änderung ist nicht zu Ende<`, `1">One change is not over<`},
		{model.StateReverting, model.StateApplied, `1">Eine Änderung ist nicht zu Ende<`, `1">One change is not over<`},
		{model.StateApplied, model.StateStuck, `2">Eine Änderung ist nicht zu Ende<`, `2">One change is not over<`},
		{model.StateReverting, model.StateStuck, `1">2 Änderungen sind nicht zu Ende<`, `1">2 changes are not over<`},
		{model.StateUndone, model.StateFailed, "", ""},
	} {
		for i, state := range []model.ChangeState{c.music, c.books} {
			if err := log.SetState(int64(i+1), state, ""); err != nil {
				t.Fatal(err)
			}
		}
		notOver(t, server, "de", c.says)
		notOver(t, server, "en", c.en)
	}
}

// notOver looks for this link to a change on both pages of the maintenance, or with "" for
// calm.
func notOver(t *testing.T, server *httptest.Server, lang, says string) {
	t.Helper()
	const link = `<p class="sub"><a href="/verlauf/`
	calms := map[string]string{"de": calm, "en": "None of it is urgent"}
	for _, path := range []string{"/wartung", carePage} {
		_, body := get(t, server, path, lang)
		if strings.Contains(body, calms[lang]) != (says == "") || strings.Contains(body, link) != (says != "") || says != "" && !strings.Contains(body, link+says) {
			t.Errorf("%s: want %q\n%s", path, says, body)
		}
	}
}

// brokenDisk writes one step; from the next on nothing works.
type brokenDisk struct {
	*apply.Writer
	left int
}

func (b *brokenDisk) broken() error {
	if b.left > 0 {
		return nil
	}
	return testkit.ErrFail
}

func (b *brokenDisk) Do(step model.Step) error {
	if err := b.broken(); err != nil {
		return err
	}
	b.left--
	return b.Writer.Do(step)
}

func (b *brokenDisk) Status(step model.Step) (apply.Status, error) {
	if err := b.broken(); err != nil {
		return "", err
	}
	return b.Writer.Status(step)
}

func (b *brokenDisk) Clean(step model.Step) error {
	return cmp.Or(b.broken(), b.Writer.Clean(step))
}

// An album that is half in the library, as the disk failed, is told until it is back: also
// after a new start that could not repair it.
func TestCalmDiskFails(t *testing.T) {
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	musicRead(s)
	testkit.Album(t, s.music, "auto/Sea", ".flac", 2)
	var wishes []plan.Wish
	for _, name := range []string{"track 1.flac", "track 2.flac"} {
		place := model.Place{Root: model.RootInbox, Rel: "auto/Sea/" + name}
		sum, err := scan.SumAt(s.music, place)
		if err != nil {
			t.Fatal(err)
		}
		wishes = append(wishes, plan.Wish{Track: model.Track{Place: place}, Sum: sum, Path: "New/Sea/" + name, Tags: model.Tags{"ALBUM": {"Sea"}}})
	}
	planned, err := plan.Import("Sea", wishes, nil, nil, model.ImagesKeep)
	if err != nil {
		t.Fatal(err)
	}
	start := func(steps int) *change.Service {
		d := databases[server]
		return change.New(repos.NewChanges(d), repos.NewMark(d), &brokenDisk{apply.New(s.music, apply.Writable), steps}, s.music)
	}
	changes := start(1)
	if planned, err = changes.Preview(plan.Clear(planned, "auto/Sea", time.Now()), model.OriginOwner); err != nil {
		t.Fatal(err)
	}

	says := fmt.Sprintf(`%d">Eine Änderung ist nicht zu Ende<`, planned.ID)
	if err := changes.Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.music[model.RootLibrary], "New/Sea/track 1.flac")); err != nil {
		t.Fatal(err)
	}
	notOver(t, server, "de", says)

	if err := start(0).Repair(); !errors.Is(err, testkit.ErrFail) {
		t.Fatal(err)
	}
	notOver(t, server, "de", says)

	if err := start(100).Repair(); err != nil {
		t.Fatal(err)
	}
	notOver(t, server, "de", "")
}
