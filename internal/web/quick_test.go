package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// quickSite has albums and artists whose names need care in a search.
func quickSite(t *testing.T) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	entry := func(folder, artist, id, title string) model.Entry {
		return model.Entry{Album: model.Album{Folder: folder, Artist: artist, Title: title, Tracks: 1},
			Tracks: []model.TrackRow{{Name: "1.flac", Tags: model.Tags{"MUSICBRAINZ_ALBUMARTISTID": {id}}}}}
	}
	err := repos.NewAlbums(d).Put([]model.Entry{
		entry("Ann/Deep Fog", "Ann", "", "Deep Fog"),
		entry("Ann/Fog", "Ann", "", "Fog"),
		entry("Bo/Möwe", "Bo", "", "Möwe"),
		entry("Cy/100%", "Cy_Do", "", "100% Sure"),
		entry("Dee/<i>", "Dee & <b>", "", `<script>alert(1)</script>`),
		entry("Fogg/Sea", "Fogg", "", "Sea"),
	})
	if err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)))
}

var quickName = regexp.MustCompile(`<a class="r"[^>]*><span>([^<]*)</span>`)

// found are the names of the hits for text, in their order.
func found(t *testing.T, server *httptest.Server, text, lang string) []string {
	t.Helper()
	code, page := get(t, server, "/suche?teil=1&q="+url.QueryEscape(text), lang)
	if code != http.StatusOK {
		t.Fatalf("%q: %d", text, code)
	}
	var out []string
	for _, hit := range quickName.FindAllStringSubmatch(page, -1) {
		out = append(out, hit[1])
	}
	return out
}

func TestQuickSearch(t *testing.T) {
	server := quickSite(t)

	for name, one := range map[string]struct {
		text, lang string
		want       []string
	}{
		"begins before holds":  {"fog", "de", []string{"Fog", "Sea", "Deep Fog", "Fogg"}},
		"any case":             {"MÖW", "de", []string{"Möwe"}},
		"accents count":        {"mowe", "de", nil},
		"percent is itself":    {"%", "de", []string{"100% Sure"}},
		"underscore is itself": {"_", "de", []string{"100% Sure", "Cy_Do"}},
		"blank":                {"  ", "de", nil},
		"a page in German":     {"verlauf", "de", []string{"Verlauf"}},
		"a page in English":    {"history", "en", []string{"History"}},
		"an action":            {"zurücknehmen", "de", []string{"Änderung zurücknehmen"}},
	} {
		if got := found(t, server, one.text, one.lang); !slices.Equal(got, one.want) {
			t.Errorf("%s: %q, want %q", name, got, one.want)
		}
	}
}

// Names from the files are text, and no hit leads to anything but a page.
func TestQuickSafe(t *testing.T) {
	server := quickSite(t)

	_, hits := get(t, server, "/suche?teil=1&q=alert", "de")
	if strings.Contains(hits, "<script>") || !strings.Contains(hits, "&lt;script&gt;") {
		t.Errorf("a name is not escaped: %s", hits)
	}
	_, page := get(t, server, "/suche?q=Dee", "de")
	if strings.Contains(page, "Dee & <b>") || !strings.Contains(page, "Dee &amp; &lt;b&gt;") {
		t.Error("an artist is not escaped on the page")
	}

	// Every hit of an action is a page that is there, and only a link.
	for _, text := range []string{"a", "e", "n"} {
		_, hits := get(t, server, "/suche?teil=1&q="+text, "de")
		if strings.Contains(hits, "<form") || strings.Contains(hits, "<button") {
			t.Errorf("%q: a hit does more than lead to a page", text)
		}
	}
	if _, empty := get(t, server, "/suche", "de"); strings.Contains(empty, `class="r"`) {
		t.Error("hits without a text")
	}
}

func TestQuickSignedOut(t *testing.T) {
	server := quickSite(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	for _, path := range []string{"/suche?q=fog", "/suche?teil=1&q=fog"} {
		res, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusSeeOther {
			t.Errorf("%s without sign-in: %d", path, res.StatusCode)
		}
	}
}
