package web_test

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

var (
	askedAction = regexp.MustCompile(`action="([^"]*)"`)
	askedLeave  = regexp.MustCompile(`<a class="btn[^"]*" href="([^"]*)"`)
	// stamped are the parts of a plan that no two runs share.
	stamped = regexp.MustCompile(`\d{8}-\d{6}(\.\d{3})?`)
)

// question is what a page that asks first sends, and where its other button leads.
type question struct {
	action, leave string
	form          url.Values
}

// asked sends a request without a yes and returns the form of the page that asks.
func asked(t *testing.T, server *httptest.Server, path string, form url.Values) question {
	t.Helper()
	status, body := postBody(t, server, path, form)
	for piece := range strings.SplitSeq(body, "<form ") {
		piece, _, _ = strings.Cut(piece, "</form>")
		if status != http.StatusOK || !strings.Contains(piece, `name="confirm"`) {
			continue
		}
		out := question{action: html.UnescapeString(askedAction.FindStringSubmatch(piece)[1]), leave: html.UnescapeString(askedLeave.FindStringSubmatch(piece)[1]), form: url.Values{}}
		for _, m := range formInput.FindAllStringSubmatch(piece, -1) {
			out.form.Add(m[1], html.UnescapeString(m[2]))
		}
		return out
	}
	t.Fatalf("%s: %d, does not ask:\n%s", path, status, body)
	return question{}
}

// check compares a form with what it has always sent.
func (q question) check(t *testing.T, action, leave, form string) question {
	t.Helper()
	sent, err := url.QueryUnescape(q.form.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if q.action != action || q.leave != leave || sent != form {
		t.Errorf("the form is\n%q, %q, %q, want\n%q, %q, %q", q.action, q.leave, sent, action, leave, form)
	}
	return q
}

// yes presses the button and waits until the changes come to an end.
func (q question) yes(t *testing.T, server *httptest.Server, over func() bool) {
	t.Helper()
	if status, to := postLocation(t, server, q.action, q.form); status != http.StatusSeeOther {
		t.Fatalf("%s: %d %s", q.action, status, to)
	}
	until(t, over)
}

// planned writes down all changes there are, step by step.
func planned(t *testing.T, server *httptest.Server) string {
	t.Helper()
	log := repos.NewChanges(databases[server])
	list, err := log.List(99)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, c := range slices.Backward(list) {
		c, err := log.Get(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%d %s %s %q in %s, replaces %q, undoes %d, run %d\n", c.ID, c.Kind, c.State, c.Title, c.Folder, c.Replaces, c.Undoes, c.Run)
		for _, step := range c.Steps {
			fmt.Fprintf(&out, "  %s %s > %s\n", step.Kind, step.From, step.To)
		}
	}
	return stamped.ReplaceAllString(out.String(), "<time>")
}

// inState waits for a change to come to a state.
func inState(server *httptest.Server, id int64, state model.ChangeState) func() bool {
	return func() bool {
		c, err := repos.NewChanges(databases[server]).Get(id)
		return err == nil && c.State == state
	}
}

// The questions about the inbox and the history send what they have always
// sent, and what a yes does is the same.
func TestAskedInbox(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 1)
	testkit.Album(t, folders, "bootleg/Old", ".flac", 1)
	testkit.Album(t, folders, "bootleg/Mix", ".flac", 1)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "bootleg/Mix/2.flac"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	if err := in.Pass(t.Context(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(d)
	found, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	mix := found["bootleg/Mix"]
	mix.Albums = []model.Group{{Name: "Sea", Tracks: 1, Files: "2.flac", Stays: "cover.jpg"}, {Name: "old album", Tracks: 1, Files: "track 1.flac"}}
	if err := matches.Set(mix); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)

	asked(t, server, manyMove, url.Values{"pick": {pickOf("0", "bootleg/Live")}, "lane": {"preview"}}).
		check(t, manyMove, "/eingang", "confirm=1&lane=preview&pick=0:bootleg/Live").
		yes(t, server, inState(server, 1, model.StateApplied))
	asked(t, server, manyTrash, url.Values{"pick": {pickOf("0", "bootleg/Old")}}).
		check(t, manyTrash, "/eingang", "confirm=1&pick=0:bootleg/Old").
		yes(t, server, inState(server, 2, model.StateApplied))
	split := asked(t, server, splitPath, url.Values{"folder": {"bootleg/Mix"}})
	if split.form.Get("seen") == "" {
		t.Error("the form does not say what was shown")
	}
	split.check(t, splitPath, "/eingang", "confirm=1&folder=bootleg/Mix&seen="+split.form.Get("seen")).
		yes(t, server, inState(server, 3, model.StateApplied))

	asked(t, server, "/verlauf/1/zuruecknehmen", nil).
		check(t, "/verlauf/1/zuruecknehmen", "/verlauf/1", "confirm=1").
		yes(t, server, inState(server, 1, model.StateUndone))
	if err := repos.NewChanges(d).SetState(2, model.StateStuck, "in the way"); err != nil {
		t.Fatal(err)
	}
	asked(t, server, "/verlauf/2/erneut", nil).
		check(t, "/verlauf/2/erneut", "/verlauf/2", "confirm=1").
		yes(t, server, inState(server, 2, model.StateFailed))

	if got := planned(t, server); got != askedInboxPlans {
		t.Errorf("the changes are\n%s\nwant\n%s", got, askedInboxPlans)
	}
}

const askedInboxPlans = `1 shelve undone "bootleg/Live" in bootleg/Live, replaces "", undoes 0, run 0
  move inbox:bootleg/Live/cover.jpg > inbox:preview/Live/cover.jpg
  move inbox:bootleg/Live/track 1.flac > inbox:preview/Live/track 1.flac
2 shelve failed "bootleg/Old" in bootleg/Old, replaces "", undoes 0, run 0
  move inbox:bootleg/Old/cover.jpg > trash:<time>-inbox/bootleg/Old/cover.jpg
  move inbox:bootleg/Old/track 1.flac > trash:<time>-inbox/bootleg/Old/track 1.flac
3 shelve applied "bootleg/Mix" in bootleg/Mix, replaces "", undoes 0, run 0
  move inbox:bootleg/Mix/2.flac > inbox:bootleg/Mix - Sea/2.flac
  move inbox:bootleg/Mix/track 1.flac > inbox:bootleg/Mix - old album/track 1.flac
4 undo applied "bootleg/Live" in bootleg/Live, replaces "", undoes 1, run 0
  move inbox:preview/Live/track 1.flac > inbox:bootleg/Live/track 1.flac
  move inbox:preview/Live/cover.jpg > inbox:bootleg/Live/cover.jpg
`

// The same for the audiobooks: a run of texts, one of folders, and both back.
func TestAskedBooks(t *testing.T) {
	const library, back = "Novels & Plays", fixPage + "/zuruecknehmen"
	server, service, begin, root := fixing(t, map[string]string{"Ann/A": "\xfc", "Ann/B": "\xe4"})
	begin()
	tidy{t, root, t.TempDir()}.file("Ann/x/1.m4b", "Fog|Ann")
	watching(t, inboxes[server])
	over := func() bool {
		careOf(t, service).AwaitFix(t.Context(), library)
		_, err := service.Scan(t.Context(), library, func(look func() error) error { return look() })
		return err == nil
	}
	over()
	list := func(body string) url.Values {
		form := picked(body)
		form.Del("confirm")
		return form
	}

	texts := list(says(t, server, fixPage+"?art=book.desc"))
	asked(t, server, fixPage+"/texte", texts).
		check(t, fixPage+"/texte", fixPage+"?art=book.desc&haken=keine#liste", "buch="+strings.Join(texts["buch"], "&buch=")+"&confirm=1").yes(t, server, over)
	folders := list(folderList(t, server))
	asked(t, server, fixPage+"/verschieben", folders).
		check(t, fixPage+"/verschieben", fixPage+"?art=book.folder&haken=keine#liste", "buch="+folders.Get("buch")+"&confirm=1").yes(t, server, over)
	asked(t, server, back, url.Values{"durchgang": {"2"}}).
		check(t, back, fixPage, "confirm=1&durchgang=2").yes(t, server, over)
	asked(t, server, "/verlauf/1/zuruecknehmen", nil).
		check(t, "/verlauf/1/zuruecknehmen", "/verlauf/1", "confirm=1").
		yes(t, server, inState(server, 1, model.StateUndone))

	if got := planned(t, server); got != askedBookPlans {
		t.Errorf("the changes are\n%s\nwant\n%s", got, askedBookPlans)
	}
}

const askedBookPlans = `1 text undone "A" in Ann/A, replaces "", undoes 0, run 1
  move library:Ann/A/desc.txt > trash:<time>-edited/Ann/A/desc.txt
  write library:Ann/A/desc.txt > library:Ann/A/desc.txt
2 text applied "B" in Ann/B, replaces "", undoes 0, run 1
  move library:Ann/B/desc.txt > trash:<time>-edited/Ann/B/desc.txt
  write library:Ann/B/desc.txt > library:Ann/B/desc.txt
3 move undone "Fog" in Ann/Fog, replaces "Ann/x", undoes 0, run 2
  move library:Ann/x/1.m4b > library:Ann/Fog/Fog.m4b
4 undo applied "Fog" in Ann/Fog, replaces "Ann/x", undoes 3, run 0
  move library:Ann/Fog/Fog.m4b > library:Ann/x/1.m4b
5 undo applied "A" in Ann/A, replaces "", undoes 1, run 0
  move library:Ann/A/desc.txt > trash:<time>-1/Ann/A/desc.txt
  move trash:<time>-edited/Ann/A/desc.txt > library:Ann/A/desc.txt
`

// And for a heap that may be several books.
func TestAskedMixed(t *testing.T) {
	const store = "/eingang/hoerbuch/einlagern"
	a := newArrivals(t)
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: quickJoiner{t}})
	a.serve(t)
	a.add(t, "fog.mp3", "Fog", "Ann")
	a.add(t, "sea.mp3", "Sea", "Bob")
	button := a.preview(t)
	mixed := asked(t, a.server, store, button)
	mixed.check(t, store, arrivalAt("", heap), "change="+button.Get("change")+"&confirm=1&folder="+heap+"&seen="+a.idle(heap).Mix.Seen())
}
