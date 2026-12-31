package web_test

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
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

var (
	tagged  = regexp.MustCompile(`<[^>]*>`)
	termed  = regexp.MustCompile(`(?s)<dt>(.*?)</dt>\s*<dd[^>]*>(.*?)</dd>`)
	blocks  = regexp.MustCompile(`</div>`)
	medium  = regexp.MustCompile(`(?s)<h3 class="h-label">(.*?)</h3>\s*<ol class="entry-listing">(.*?)</ol>`)
	listing = regexp.MustCompile(`(?s)<li><span>(.*?)</span><span>(.*?)<small>(.*?)</small></span><span>(.*?)</span></li>`)
)

// text is a piece of a page as it reads.
func text(piece string) string {
	return strings.TrimSpace(html.UnescapeString(tagged.ReplaceAllString(piece, "")))
}

// displayed is what the finished entry shows, by the name of the field that
// is sent for it.
func displayed(t *testing.T, body string) map[string][]string {
	t.Helper()
	_, panel, ok := strings.Cut(body, `id="absenden"`)
	if !ok {
		t.Fatal("no finished entry")
	}
	panel, _, _ = strings.Cut(panel, "</aside>")

	out := map[string][]string{}
	terms := map[string]string{}
	for _, found := range termed.FindAllStringSubmatch(panel, -1) {
		terms[text(found[1])] = found[2]
	}
	read := func(term string) []string { return strings.Split(text(terms[term]), " · ") }
	out["name"] = []string{text(terms["Titel"])}
	out["comment"] = []string{text(terms["Unterscheidung"])}
	out["status"] = []string{text(terms["Status"])}
	out["type"] = read("Art")
	out["barcode"] = []string{text(terms["Barcode"])}
	out["artist_credit.names.0.name"] = []string{text(terms["Künstler"])}
	out["artist_credit.names.0.artist.name"] = out["artist_credit.names.0.name"]

	date := read("Erschienen")
	for i, part := range strings.Split(date[0], "-") {
		out["events.0.date."+[]string{"year", "month", "day"}[i]] = []string{part}
	}
	out["events.0.country"] = date[1:]
	label := read("Label")
	out["labels.0.name"], out["labels.0.catalog_number"] = label[:1], label[1:]
	for i, link := range blocks.Split(terms["Links"], -1) {
		out[fmt.Sprintf("urls.%d.url", i)] = []string{text(link)}
	}
	out["edit_note"] = []string{text(terms["Bemerkung"])}

	for i, disc := range medium.FindAllStringSubmatch(panel, -1) {
		at := fmt.Sprintf("mediums.%d.", i)
		head := strings.Split(text(disc[1]), " · ")
		out[at+"format"], out[at+"name"] = head[1:2], head[2:]
		for j, track := range listing.FindAllStringSubmatch(disc[2], -1) {
			on := fmt.Sprintf("%strack.%d.", at, j)
			out[on+"number"] = []string{text(track[1])}
			out[on+"name"] = []string{text(track[2])}
			out[on+"artist_credit.names.0.name"] = []string{text(track[3])}
			out[on+"artist_credit.names.0.artist.name"] = []string{text(track[3])}
			out[on+"length"] = []string{text(track[4])}
		}
	}
	return out
}

// asRead is a value of the form as the page writes it: the status as a word,
// a length in minutes.
func asRead(t *testing.T, name, value string) string {
	t.Helper()
	if name == "status" && value == "official" {
		return "Offiziell erschienen"
	}
	if !strings.HasSuffix(name, ".length") {
		return value
	}
	ms, err := strconv.Atoi(value)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%d:%02d", ms/60000, ms/1000%60)
}

// shownAtItsPlace wants every value of the form at its own field, but the
// way back.
func shownAtItsPlace(t *testing.T, body string) {
	t.Helper()
	shown := displayed(t, body)
	for _, sent := range sends(t, body, "https://musicbrainz.org/release/add") {
		name, value, _ := strings.Cut(sent, "=")
		if name == "redirect_uri" {
			continue
		}
		if want := asRead(t, name, value); !slices.Contains(shown[name], want) {
			t.Errorf("%s is sent as %q, shown there is %q", name, value, shown[name])
		}
	}
}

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

	shownAtItsPlace(t, body)

	// All agree: the last step is on, and nothing is asked.
	same := drafted(t, fullDraft(), model.DraftSource{Place: "Discogs", Address: "https://www.discogs.com/release/1", Draft: fullDraft()})
	holds(t, same, fogEntry, `<li aria-current="step"><a href="#absenden">`, "!name=\"aus.", `<details class="fold" id="angaben">`)

	// Without a title nothing can be sent: the fields are open.
	lacking := drafted(t, model.Draft{Artist: "Ann"})
	holds(t, lacking, fogEntry, `<details class="fold" id="angaben" open>`, "!musicbrainz.org/release/add")
}

// releases are the albums of Ann, newest first: group i+1 has the i-th date.
func releases(t *testing.T, watched *repos.Watched, list model.ListState, dates ...string) {
	t.Helper()
	var groups []model.ReleaseGroup
	for i, date := range dates {
		groups = append(groups, model.ReleaseGroup{ID: groupID(i + 1), Title: fmt.Sprintf("Fog %d", i+1), Type: "Album", FirstDate: date})
	}
	if err := watched.SetGroups(annID, groups, list, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// After hiding a release the list goes on at the next one, else the one
// before, also past what one page lists.
func TestHideGoesOn(t *testing.T) {
	server, watched := newsWorld(t)
	dates := []string{"2000"} // group 1 is in the library
	for i := range 203 {
		dates = append(dates, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -i).Format(time.DateOnly))
	}
	dates = append(dates, "2998-01-01", "2999-01-01")
	releases(t, watched, model.ListWhole, dates...)

	hide := func(id int, view, want string) {
		t.Helper()
		_, to := postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {groupID(id)}, "liste": {view}})
		if to != want {
			t.Errorf("hiding %d leads to %q, want %q", id, to, want)
		}
	}
	hide(2, "neu", "/neues#"+groupID(3))
	hide(202, "neu", "/neues#"+groupID(203)) // 201st of then 202: not yet on the page
	holds(t, server, "/neues", `id="`+groupID(203)+`"`)
	hide(204, "neu", "/neues#"+groupID(203)) // the last: the one before
	hide(204, "neu", "/neues")               // gone already
	hide(205, "angekuendigt", "/neues/angekuendigt#"+groupID(206))
	hide(206, "angekuendigt", "/neues/angekuendigt")
}

// A month or year that is not surely over is not "out": it stands with the
// announced, and menu, tab and tile count alike.
func TestNewsUnsureDay(t *testing.T) {
	server, watched := newsWorld(t)
	year, month := time.Now().Format("2006"), time.Now().Format("2006-01")
	releases(t, watched, model.ListWhole, "2000", "2021-05-04", year, month)

	holds(t, server, "/neues", "Fog 2", "!Fog 3", "!Fog 4", `Erschienen <span class="count">1</span>`, `<span>Neues <span class="count">1</span></span>`)
	holds(t, server, "/neues/angekuendigt", "Fog 3", "Fog 4", "!Fog 2", "· "+year+"</small>", `!name="werk"`)
	holds(t, server, "/", `<b class="figure">1</b><span class="name">Neu erschienen</span><span class="text">zuletzt „Fog 2“</span>`)
}

// "Nothing new" says no more than is known: the tile names the reason, and
// releases without a date have a way to them.
func TestNewsKnowsLess(t *testing.T) {
	server, watched := newsWorld(t)
	const undated, way = "Alben ohne Datum", `href="/kuenstler/` + annID + `?ansicht=fehlt"`
	holds(t, server, "/neues", "!"+undated)

	releases(t, watched, model.ListCut, "2000")
	holds(t, server, "/", "Auskunft unvollständig oder alt.", "!Noch nicht alle gefragt.", "!"+noNews)
	holds(t, server, "/neues/beobachtet", "nicht vollständig")

	releases(t, watched, model.ListWhole, "", "", "") // the first is in the library
	holds(t, server, "/", "Nichts Neues mit Datum.", "!"+noNews)
	holds(t, server, "/neues", noNews, undated+" fehlen: 2.", way)

	postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {groupID(2)}})
	postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {groupID(3)}})
	holds(t, server, "/", noNews)
	holds(t, server, "/neues", "!"+undated)
}

// An unknown length is not none, and the button says how much it sends.
func TestEntryListing(t *testing.T) {
	draft := fullDraft()
	draft.Discs[1].Tracks[0].Length = 0
	server := drafted(t, draft)
	holds(t, server, fogEntry, "!<span>0:00</span>", `<span>Tide<small>Cy</small></span><span>–</span>`, `<span class="sub">–</span>`, `<p class="sub">3 Titel, 2 Discs</p>`)

	draft.Discs = []model.DraftDisc{{Tracks: []model.DraftTrack{{Title: "Mist", Length: time.Second}}}}
	holds(t, drafted(t, draft), fogEntry, `<p class="sub">1 Titel, 1 Disc</p>`)
}

// The step that asks for an answer is the one that is on.
func TestEntryStaleStep(t *testing.T) {
	server, d := draftedIn(t, fullDraft(), model.DraftSource{Place: "Discogs", Address: "https://www.discogs.com/release/1", Draft: fullDraft()})
	if err := repos.NewMatches(d).Set(model.Found{Folder: "prepare/Fog", Searched: time.Now(), Tries: 1, Files: 9}); err != nil {
		t.Fatal(err)
	}
	holds(t, server, fogEntry, "Angaben behalten", `<li aria-current="step"><a href="#absenden">`, `<li><a href="#abweichungen">`)
}

// "Nothing new" also names what may be out by now, with a way to it.
func TestNewsMaybeOut(t *testing.T) {
	server, watched := newsWorld(t)
	const maybe, way = "die schon erschienen sein können", `können: 1. <a href="/neues/angekuendigt">Angekündigt</a>`
	year := time.Now().Year()

	releases(t, watched, model.ListWhole, "2000", strconv.Itoa(year+1))
	holds(t, server, "/", noNews)
	holds(t, server, "/neues", noNews, "!"+maybe)

	releases(t, watched, model.ListWhole, "2000", strconv.Itoa(year))
	holds(t, server, "/", "Nichts sicher Neues.", "!"+noNews)
	holds(t, server, "/neues", noNews, way)
}

// The page of an artist tells apart what may not be out yet as the news do.
func TestDiscographyUnsureDay(t *testing.T) {
	server, watched := newsWorld(t)
	releases(t, watched, model.ListWhole, "2000", time.Now().Format("2006"))
	holds(t, server, "/kuenstler/"+annID, "<em>angekündigt</em>", "!<em>fehlt</em>")
}

// An album another watched one has a date for does not lack one.
func TestUndatedKnownElsewhere(t *testing.T) {
	server, watched := newsWorld(t)
	releases(t, watched, model.ListWhole, "", "")
	if err := watched.Add(model.Watched{ID: boID, Name: "Harbour", Kind: model.WatchLabel, Since: "2020-01-01", Kinds: []string{model.KindAlbum}}); err != nil {
		t.Fatal(err)
	}
	dated := []model.ReleaseGroup{{ID: groupID(2), Title: "Fog 2", Type: "Album", FirstDate: "2024-05-04"}}
	if err := watched.SetGroups(boID, dated, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	holds(t, server, "/neues", "Fog 2", "!Alben ohne Datum")
}

// What the hint on albums without a date counts can be hidden where it leads,
// and the page goes on at the next one.
func TestHideUndated(t *testing.T) {
	server, watched := newsWorld(t)
	releases(t, watched, model.ListWhole, "", "", "", "", "2021-05-04") // the first is in the library
	page := "/kuenstler/" + annID
	hides := func(id int) string {
		return `name="id" value="` + groupID(id) + `"`
	}
	holds(t, server, page+"?ansicht=fehlt", hides(2), hides(3), hides(4), "!"+hides(1), "!"+hides(5),
		`<input type="hidden" name="von" value="`+annID+`"><input type="hidden" name="ansicht" value="fehlt">`)

	hide := func(id int, look, want string) {
		t.Helper()
		_, to := postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {groupID(id)}, "von": {annID}, "ansicht": {look}})
		if to != want {
			t.Errorf("hiding %d leads to %q, want %q", id, to, want)
		}
	}
	hide(3, "fehlt", page+"?ansicht=fehlt#"+groupID(4))
	hide(4, "", page+"#"+groupID(2))
	hide(2, "", page)
	holds(t, server, page, "Fog 2", "!"+hides(2))
	holds(t, server, "/neues", "!Alben ohne Datum")

	status, to := postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {groupID(2)}, "von": {"https://elsewhere.example"}})
	if status == http.StatusSeeOther {
		t.Errorf("a made-up artist leads to %q", to)
	}
}

// labelled has a label list the album that Ann's list dates ann: under date,
// watched since and for the kind.
func labelled(t *testing.T, watched *repos.Watched, ann, date, since, kind string) {
	t.Helper()
	releases(t, watched, model.ListWhole, "", ann) // the first is in the library
	if err := watched.Add(model.Watched{ID: boID, Name: "Harbour", Kind: model.WatchLabel, Since: since, Kinds: []string{kind}}); err != nil {
		t.Fatal(err)
	}
	groups := []model.ReleaseGroup{{ID: groupID(2), Title: "Fog 2", Type: "Album", FirstDate: date}}
	if err := watched.SetGroups(boID, groups, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// Tile, news and discography take over a date one watched one knows where a
// list has none or a vaguer one, and leave a list's own.
func TestNewsAgree(t *testing.T) {
	year := time.Now().Format("2006")
	const (
		album, ep = model.KindAlbum, model.KindEP
		fresh     = `<b class="figure">1</b><span class="name">Neu erschienen</span><span class="text">zuletzt „Fog 2“</span>`
		lacking   = "Alben ohne Datum"
		soon      = "<em>angekündigt</em>"
		missing   = "<em>fehlt</em>"
	)
	for _, c := range []struct {
		name, ann, label, since, kind string
		tile                          string
		news, announced, page         []string
	}{
		{"label watched later", "", "2024-05-04", "2026-06-01", album, fresh, []string{"Fog 2", "!" + lacking}, []string{"!Fog 2"}, []string{missing, "2024", "!" + soon}},
		{"label watched for EPs", "", "2024-05-04", "2020-01-01", ep, fresh, []string{"Fog 2", "!" + lacking}, []string{"!Fog 2"}, []string{missing, "2024", "!" + soon}},
		// A date Ann's list has to the day or year stays hers.
		{"an old album brought out anew", "1999", time.Now().AddDate(0, 0, -3).Format(model.DateFormat), time.Now().AddDate(0, 0, -60).Format(model.DateFormat), album, fresh, []string{"Fog 2"}, []string{"!Fog 2"}, []string{missing, "1999", "!" + soon}},
		{"two that differ", "2999", "2024-05-04", "2020-01-01", album, fresh, []string{"Fog 2"}, []string{"!Fog 2"}, []string{soon, "2999", "!" + missing}},
		{"this year", "", year, "2020-01-01", ep, "Nichts sicher Neues.", []string{"!Fog 2", "!" + lacking}, []string{"Fog 2"}, []string{soon, "!" + missing}},
		{"to come", "", "2999", "2020-01-01", album, noNews, []string{"!Fog 2", "!" + lacking}, []string{"Fog 2"}, []string{soon, "!" + missing}},
		{"old", "", "1999", "2020-01-01", album, noNews, []string{noNews, "!" + lacking}, []string{"!Fog 2"}, []string{missing, "1999", "!" + soon}},
		{"no date anywhere", "", "", "2020-01-01", album, "Nichts Neues mit Datum.", []string{lacking}, []string{"!Fog 2"}, []string{missing}},
	} {
		t.Run(c.name, func(t *testing.T) {
			server, watched := newsWorld(t)
			labelled(t, watched, c.ann, c.label, c.since, c.kind)
			holds(t, server, "/", c.tile)
			holds(t, server, "/neues", c.news...)
			holds(t, server, "/neues/angekuendigt", c.announced...)
			holds(t, server, "/kuenstler/"+annID, c.page...)
		})
	}
}

// The start page opens when the doubts about the news cannot be read, and then
// says nothing about them: whether the count of the news fails with them or not.
func TestNewsUnread(t *testing.T) {
	for _, c := range []struct{ broken, want string }{
		{"UPDATE discography SET secondary = 'broken'", "!<b class=\"figure\">"},
		{"UPDATE discography_asked SET asked = 'broken'", "Auskunft nicht lesbar."},
	} {
		unreadable(t, c.broken, c.want)
	}
}

func unreadable(t *testing.T, broken, want string) {
	t.Helper()
	d := testkit.Database(t)
	// Without an album the start page has no tiles.
	if err := repos.NewAlbums(d).Put([]model.Entry{credit("Ann/One", "Ann", annID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	watched := repos.NewWatched(d)
	if err := watched.Add(model.Watched{ID: annID, Name: "Ann", Kind: model.WatchArtist, Since: "2020-01-01", Kinds: []string{model.KindAlbum}}); err != nil {
		t.Fatal(err)
	}
	releases(t, watched, model.ListWhole, "")
	if _, err := d.Exec(broken); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	if code, _ := get(t, server, "/", "de"); code != http.StatusOK {
		t.Fatalf("/: %d", code)
	}
	holds(t, server, "/", want, "!"+noNews, "!Nichts Neues mit Datum.")
}
