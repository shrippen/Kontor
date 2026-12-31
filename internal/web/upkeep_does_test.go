package web_test

import (
	"html"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// What the maintenance does, whatever it looks like: its forms with what they
// send, where it leads and what it explains.

var (
	pageMain  = regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`)
	pageForm  = regexp.MustCompile(`(?s)<form([^>]*)>(.*?)</form>`)
	pageSent  = regexp.MustCompile(`<(?:input|button)([^>]*)>`)
	pageAttr  = regexp.MustCompile(`([a-z-]+)="([^"]*)"`)
	pageLink  = regexp.MustCompile(`href="(/[^"]*)"`)
	seenValue = regexp.MustCompile(`=[0-9a-f]{8,}:`)
)

func attributes(text string) map[string]string {
	out := map[string]string{}
	for _, a := range pageAttr.FindAllStringSubmatch(text, -1) {
		out[a[1]] = html.UnescapeString(a[2])
	}
	return out
}

// forms of a page, each "action: name=value …", ticked boxes marked with "+".
func forms(body string) (out []string) {
	main := pageMain.FindStringSubmatch(body)[1]
	for _, form := range pageForm.FindAllStringSubmatch(main, -1) {
		var sent []string
		for _, field := range pageSent.FindAllStringSubmatch(form[2], -1) {
			a := attributes(field[1])
			if a["name"] == "" {
				continue
			}
			one := seenValue.ReplaceAllString(a["name"]+"="+a["value"], "=_:")
			if strings.HasSuffix(strings.TrimSpace(field[1]), " checked") {
				one = "+" + one
			}
			sent = append(sent, one)
		}
		slices.Sort(sent)
		out = append(out, attributes(form[1])["action"]+": "+strings.Join(slices.Compact(sent), " "))
	}
	slices.Sort(out)
	return out
}

// does checks a page: exactly these forms, at least these links, these texts.
func does(t *testing.T, name, body string, wantForms, links []string, keys ...string) {
	t.Helper()
	if got := forms(body); !slices.Equal(got, wantForms) {
		t.Errorf("%s: forms\n%q\nwant\n%q", name, got, wantForms)
	}
	have := map[string]bool{}
	for _, link := range pageLink.FindAllStringSubmatch(body, -1) {
		have[html.UnescapeString(link[1])] = true
	}
	for _, link := range links {
		if !have[link] {
			t.Errorf("%s: no way to %s among %q", name, link, slices.Sorted(maps.Keys(have)))
		}
	}
	for _, key := range keys {
		if text := i18n.T(i18n.Pick("de"), key); !strings.Contains(html.UnescapeString(body), text) {
			t.Errorf("%s: %q is not explained", name, text)
		}
	}
}

func TestUpkeepDoesMusic(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	old := credit("Ann/Fog", "Ann", annID, groupID(1))
	bare := credit("Ann/Sea", "Ann", annID, groupID(2))
	old.Album.Year, old.Album.ReleaseID = 1999, groupID(9)
	if err := albums.Put([]model.Entry{old, bare}); err != nil {
		t.Fatal(err)
	}

	_, start := get(t, server, "/wartung", "de")
	var kinds []string
	for _, link := range pageLink.FindAllStringSubmatch(start, -1) {
		if kind, ok := strings.CutPrefix(link[1], "/wartung?art="); ok {
			kinds = append(kinds, strings.TrimSuffix(kind, "#liste"))
		}
	}
	slices.Sort(kinds)
	kinds = slices.Compact(kinds)
	if len(kinds) < 2 {
		t.Fatalf("kinds %q", kinds)
	}
	tools := []string{"/wartung/ordner", "/wartung/regeln", "/wartung/eintraege"}
	// The first finding and these two search right from the list.
	searches := map[string][]string{
		"cover":    {"/albumcover-suchen/Ann/Fog: ", "/albumcover-suchen/Ann/Sea: "},
		"nolyrics": {"/liedtexte-suchen/Ann/Fog: ", "/liedtexte-suchen/Ann/Sea: "},
	}
	does(t, "start", start, searches["cover"], tools, "upkeep.readonly")
	for _, kind := range kinds {
		_, body := get(t, server, "/wartung?art="+kind, "de")
		links := append([]string{"/wartung?art=" + kinds[0] + "#liste"}, tools...)
		if kind == "year" {
			links = append(links, albumLink("Ann/Sea"))
		}
		does(t, kind, body, searches[kind], links, "hint."+kind+".text", "upkeep.readonly")
	}
}

func albumLink(folder string) string { return "/album/" + (&url.URL{Path: folder}).EscapedPath() }

func TestUpkeepDoesBooks(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/Old": "K\xe4se"})
	for folder, title := range map[string]string{"Ann/[Fog]": "Fog", "Ann/x": "Twice", "Ann/y": "Twice", "Bob/held": "Held"} {
		testkit.Audio(t, filepath.Join(root, folder, "a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
	}
	if err := os.WriteFile(filepath.Join(root, "Bob/beside.pdf"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}

	const (
		texts, moves = fixPage + "?art=book.desc", fixPage + "?art=book.folder"
		own          = "/hoerbuecher/Novels%20&%20Plays/buch/"
		saves        = "/hoerbuecher/Novels%20&%20Plays/wartung/texte: "
		shifts       = "/hoerbuecher/Novels%20&%20Plays/wartung/verschieben: "
		look         = "/hoerbuecher/Novels%20&%20Plays/wartung/nachsehen: "
		stop         = "/hoerbuecher/Novels%20&%20Plays/wartung/stopp: "
		back         = "/hoerbuecher/Novels%20&%20Plays/wartung/zuruecknehmen: durchgang=1"
	)
	finds := []string{fixPage + "?art=book.asin#liste", fixPage + "?art=book.cover#liste", fixPage + "?art=book.desc#liste", moves + "#liste"}
	to := func(links ...string) []string { return append(slices.Clone(finds), links...) }
	held := []string{own + "Ann/x", own + "Ann/y", own + "Bob/held"}

	for name, c := range map[string]struct{ path, ticked string }{"texts": {texts, "+"}, "none": {texts + "&haken=keine", ""}} {
		_, body := get(t, server, c.path, "de")
		does(t, name, body, []string{saves + c.ticked + "buch=_:Ann/Old confirm=1"},
			to(own+"Ann/Old", texts+"&neu=1#liste", texts+"&haken=keine&neu=1#liste"),
			"hint.book.desc.text", "care.text.hint", "care.text.safe", "care.readonly")
	}

	body := folderList(t, server)
	does(t, "moves", body, []string{look, shifts + "+buch=_:Ann/[Fog] confirm=1"},
		to(append(held, own+"Ann/%5BFog%5D", moves+"&neu=1#liste", moves+"&haken=keine&neu=1#liste")...),
		"hint.book.folder.text", "care.folder.hint", "care.folder.slow", "care.folder.access", "care.folder.safe",
		"care.safe", "care.beside", "care.why.taken", "care.left.then", "care.look.hint", "care.readonly")

	_, ask := postBody(t, server, fixPage+"/verschieben", url.Values{"buch": picked(body)["buch"]})
	does(t, "ask", ask, []string{shifts + "buch=_:Ann/[Fog] confirm=1"}, []string{own + "Ann/%5BFog%5D", moves + "&haken=keine#liste"},
		"care.folder.slow", "care.folder.access", "confirm.undo")
	_, asked := postBody(t, server, fixPage+"/texte", url.Values{"buch": picked(says(t, server, texts))["buch"]})
	does(t, "ask texts", asked, []string{saves + "buch=_:Ann/Old confirm=1"}, []string{own + "Ann/Old", texts + "&haken=keine#liste"}, "confirm.undo")

	if status, _ := postLocation(t, server, fixPage+"/verschieben", picked(body)); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	_, running := get(t, server, moves, "de")
	does(t, "running", running, []string{look, stop}, to(append(held, fixPage)...), "care.fix.leave")

	begin()
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	_, done := get(t, server, moves, "de")
	does(t, "done", done, []string{look, back}, to(append(held, "/verlauf")...), "care.fix.stale", "care.safe")
}
