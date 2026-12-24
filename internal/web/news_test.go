package web_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// noNews is said only when Kontor knows it.
const noNews = "Gerade nichts Neues."

// newsWorld serves a watched artist with one album in the library, one new,
// one announced and one of old that is lacking.
func newsWorld(t *testing.T) (*httptest.Server, *repos.Watched) {
	t.Helper()
	d := testkit.Database(t)
	one := credit("Ann/One", "Ann", annID, groupID(1))
	one.Cover = &model.Cover{Color: "#336699", Thumb: []byte{1}}
	if err := repos.NewAlbums(d).Put([]model.Entry{one}); err != nil {
		t.Fatal(err)
	}
	watched := repos.NewWatched(d)
	if err := watched.Add(model.Watched{ID: annID, Name: "Ann", Kind: model.WatchArtist, Since: "2020-01-01", Kinds: []string{model.KindAlbum}}); err != nil {
		t.Fatal(err)
	}
	if err := watched.SetGroups(annID, []model.ReleaseGroup{
		{ID: groupID(1), Title: "One", Type: "Album", FirstDate: "2020-02"},
		{ID: groupID(2), Title: "Old Fog", Type: "Album", FirstDate: "1999"},
		{ID: groupID(4), Title: "Open <Sea>", Type: "Album", FirstDate: "2021-05-04"},
		{ID: groupID(5), Title: "Far Shore", Type: "Album", FirstDate: "2999"},
	}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t))), watched
}

// Each view of the news has its own address, and says which it is; all have
// the same tabs, with the number of the menu on the first.
func TestNewsTabs(t *testing.T) {
	server, _ := newsWorld(t)
	tabs := []struct{ path, text string }{
		{"/neues", `Erschienen <span class="count">1</span>`}, {"/neues/angekuendigt", "Angekündigt"}, {"/neues/beobachtet", "Beobachtet"}, {"/neues/holen", "Holen"}}
	for _, open := range tabs {
		wants := []string{`<h1 class="page-title">Neues</h1>`, `<a href="/neues" aria-current="page"><span>Neues <span class="count">1</span></span></a>`}
		for _, tab := range tabs {
			current := ""
			if tab == open {
				current = ` aria-current="page"`
			}
			wants = append(wants, `<a href="`+tab.path+`"`+current+`>`+tab.text+`</a>`)
		}
		holds(t, server, open.path, wants...)
	}
	holds(t, server, "/neues", "Open &lt;Sea&gt;", "!Far Shore", "!Old Fog", `<span class="cover-title" aria-hidden="true">Open &lt;Sea&gt;</span>`)
	holds(t, server, "/neues/angekuendigt", "Far Shore", "!Open &lt;Sea&gt;")
	holds(t, server, "/neues/beobachtet", "Nicht mehr beobachten", "!Far Shore")
	holds(t, server, "/kuenstler/"+annID, `<a href="/neues/beobachtet" aria-current="page">Beobachtet</a>`)

	// The search stands above who is watched already.
	body := holds(t, server, "/neues/beobachtet")
	if search, list := strings.Index(body, `id="suche"`), strings.Index(body, "Nicht mehr beobachten"); search < 0 || search > list {
		t.Errorf("the search is at %d, the list at %d", search, list)
	}
}

// leads is where an old address leads to.
func leads(t *testing.T, server *httptest.Server, path string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.Header.Get("Location")
}

// Old addresses, kept as bookmarks, still lead to what they showed, and a
// form goes back to the view its button is on.
func TestNewsWays(t *testing.T) {
	server, _ := newsWorld(t)
	for from, want := range map[string]string{
		"/kuenstler":                         "/neues",
		"/kuenstler?suche=Bo+%26&was=artist": "/neues/beobachtet?suche=Bo+%26&was=artist",
		"/kuenstler?seite=2":                 "/neues/beobachtet?seite=2",
		"/nachschub":                         "/neues/holen",
	} {
		if to := leads(t, server, from); to != want {
			t.Errorf("%s leads to %q, want %q", from, to, want)
		}
	}

	group := groupID(4)
	for _, c := range []struct {
		path string
		form url.Values
		want string
	}{
		{"/kuenstler/ausblenden", url.Values{"id": {groupID(5)}, "liste": {"angekuendigt"}}, "/neues/angekuendigt"},
		{"/kuenstler/suchen", url.Values{"suche": {"Bo"}}, "/neues/beobachtet?suche=Bo&was=artist#suche"},
		{"/kuenstler/" + annID + "/holen", url.Values{"werk": {group}}, "/kuenstler/" + annID + "#" + group},
		{"/kuenstler/" + annID + "/holen", url.Values{"werk": {group}, "ansicht": {"fehlt"}}, "/kuenstler/" + annID + "?ansicht=fehlt#" + group},
		{"/kuenstler/" + annID + "/holen", url.Values{"werk": {group}, "liste": {"neu"}}, "/neues#" + group},
		{"/kuenstler/ausblenden", url.Values{"id": {group}, "liste": {"https://elsewhere.example"}}, "/neues"},
		{"/kuenstler/" + annID + "/nicht-mehr", nil, "/neues/beobachtet"},
	} {
		if _, to := postLocation(t, server, c.path, c.form); to != c.want {
			t.Errorf("%s %v leads to %q, want %q", c.path, c.form, to, c.want)
		}
	}
}

// Nothing new is only said once everybody watched was asked.
func TestNewsUnsure(t *testing.T) {
	server, watched := newsWorld(t)
	for _, id := range []string{groupID(4), groupID(5)} {
		postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {id}})
	}
	const unsure = "Von 1 fehlt noch die Auskunft"
	holds(t, server, "/neues", noNews, "!"+unsure)
	holds(t, server, "/neues/angekuendigt", "Nichts angekündigt.", "!"+unsure)
	holds(t, server, "/", noNews)

	if err := watched.Add(model.Watched{ID: boID, Name: "Bo", Kind: model.WatchArtist, Since: "2020-01-01", Kinds: []string{model.KindAlbum}}); err != nil {
		t.Fatal(err)
	}
	holds(t, server, "/neues", "!"+noNews, unsure, `href="/neues/beobachtet"`)
	holds(t, server, "/neues/angekuendigt", "!Nichts angekündigt.", unsure)
	holds(t, server, "/neues/beobachtet", "noch nicht gefragt")
	holds(t, server, "/", "!"+noNews, "Noch nicht alle gefragt.")
}

// What is there and what is missing differ in words, not in colour alone; a
// link leaves only the missing.
func TestDiscographyWall(t *testing.T) {
	server, watched := newsWorld(t)
	page := "/kuenstler/" + annID
	holds(t, server, page, `href="/album/Ann/One"`, `src="/cover/Ann/One"`, `<span class="sr-only">vorhanden</span>`,
		`<a class="cover is-missing" href="https://musicbrainz.org/release-group/`+groupID(2)+`"`, "<em>fehlt</em>", "<em>angekündigt</em>",
		`aria-current="true">Alles</a>`, `<a href="?ansicht=fehlt">Nur Fehlendes</a>`, "vorhanden 1 von 4")
	holds(t, server, page+"?ansicht=fehlt", "!/album/Ann/One", "Old Fog", `aria-current="true">Nur Fehlendes</a>`, "vorhanden 1 von 4", "!Nichts fehlt")

	one := []model.ReleaseGroup{{ID: groupID(1), Title: "One", Type: "Album", FirstDate: "2020-02"}}
	for list, want := range map[model.ListState]string{model.ListWhole: "Nichts fehlt.", model.ListCut: "!Nichts fehlt."} {
		if err := watched.SetGroups(annID, one, list, time.Now()); err != nil {
			t.Fatal(err)
		}
		holds(t, server, page+"?ansicht=fehlt", want)
	}
}

var tagged = regexp.MustCompile(`<[^>]*>`)

// The entry stands in full beside its button before it is sent, and only
// what the sources see otherwise is asked; the rest is folded, not gone.
func TestEntrySteps(t *testing.T) {
	other := fullDraft()
	other.Title = "Fog and Sea"
	server := drafted(t, fullDraft(), model.DraftSource{Place: "Discogs", Address: "https://www.discogs.com/release/1", Draft: other})
	body := holds(t, server, fogEntry, `<ol class="steps is-row">`, `<a href="#quellen">Quellen</a>`, `<a href="#abweichungen">Abweichungen (1)</a>`, `<a href="#absenden">Absenden</a>`,
		`<li class="is-done"><a href="#quellen">`, `<li aria-current="step"><a href="#abweichungen">`,
		`name="aus.title"`, "!name=\"aus.artist\"", `<details class="fold" id="angaben">`,
		`<p class="sub">Jede Quelle hier steht auch als Link im Eintrag.`)

	_, panel, ok := strings.Cut(body, `id="absenden"`)
	if !ok {
		t.Fatal("no finished entry")
	}
	panel, _, _ = strings.Cut(panel, "</aside>")
	shown := html.UnescapeString(tagged.ReplaceAllString(panel, "\n"))
	lines := strings.Split(shown, "\n")
	for _, want := range []string{"Fog & Sea", "Ann", "live in Bonn", "Album", "Live", "Remix", "2021-05-04", "DE", "4006381333931", "Harbour", "HB 7",
		"Mist", "Rain <x>", "Bo", "Tide", "Cy", "1:01", "2:05", "0:03", "https://www.discogs.com/release/1"} {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, want) }) {
			t.Errorf("the entry does not show %q:\n%s", want, shown)
		}
	}

	// Every value of the form, but the way back and what is written otherwise.
	for _, sent := range sends(t, body, "https://musicbrainz.org/release/add") {
		name, value, _ := strings.Cut(sent, "=")
		if name == "redirect_uri" || name == "status" || strings.HasSuffix(name, ".length") {
			continue
		}
		if !strings.Contains(shown, value) {
			t.Errorf("%s is sent as %q, but not shown", name, value)
		}
	}

	// All agree: the last step is on, and nothing is asked.
	same := drafted(t, fullDraft(), model.DraftSource{Place: "Discogs", Address: "https://www.discogs.com/release/1", Draft: fullDraft()})
	holds(t, same, fogEntry, `<li aria-current="step"><a href="#absenden">`, "!name=\"aus.", `<details class="fold" id="angaben">`)

	// Without a title nothing can be sent: the fields are open.
	lacking := drafted(t, model.Draft{Artist: "Ann"})
	holds(t, lacking, fogEntry, `<details class="fold" id="angaben" open>`, "!musicbrainz.org/release/add")
}
