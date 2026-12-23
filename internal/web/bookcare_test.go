package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The maintenance of audiobooks: each finding with its texts, long lists in
// pages, every book linked, nothing to press. That of the music has none of it.
func TestBookCare(t *testing.T) {
	d := testkit.Database(t)
	const name = "Novels & Plays"
	bookFolders[d] = map[string]files.Folders{name: testkit.Folders(t)}
	store := repos.NewBooks(d, name)
	put := func(folder string, change func(*model.BookEntry)) {
		book := model.BookEntry{Folder: folder, Format: "m4b", Audio: 1, Color: "#336699", Book: model.Book{Title: folder[strings.Index(folder, "/")+1:], Authors: []string{"Ann"}, ASIN: "B01"}}
		change(&book)
		if err := store.Put(book); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 500 {
		put(fmt.Sprintf("Ann/#%03d <b>?", i), func(b *model.BookEntry) { b.ASIN = "" })
	}
	put("Ann/Parts", func(b *model.BookEntry) { b.Audio, b.Format = 1234, model.CodecMixed })
	put("Ann/01.01 - Fog", func(b *model.BookEntry) { b.Title = "Fog" })
	put("Ann/Sea", func(b *model.BookEntry) { b.Title = "Fog" })
	put("Lone/Man", func(b *model.BookEntry) { b.Authors = nil })
	put("Ann/Bare", func(b *model.BookEntry) { b.Color = "" })
	put("Ann/Old", func(b *model.BookEntry) { b.DescOther, b.Again = true, true })
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))

	const care = "/hoerbuecher/Novels%20&%20Plays/wartung"
	for path, want := range map[string][]string{
		care:                              {"Wartung: Novels &amp; Plays", "gelesene Bücher: 1.", "?art=book.asin#liste"},
		"/hoerbuecher/Novels%20&%20Plays": {`/wartung">Wartung</a>`},
		"/wartung":                        {`/wartung">Wartung: Novels &amp; Plays</a>`},
		care + "?art=book.asin":           {`/buch/Ann/%23000%20%3Cb%3E%3F">`, "#000 &lt;b&gt;?</a>", "ab=200#liste", `aria-current="true"`},
		care + "?art=book.asin&ab=400":    {"#499 &lt;b&gt;?</a>"},
		care + "?art=book.files":          {"1.234", "Gemischt"},
		care + "?art=book.folder":         {"<span>01.01 - Fog</span>", "<span>Fog</span>", "auch für ein anderes Buch"},
		care + "?art=book.nopath":         {"<span>Lone</span>"},
		care + "?art=book.cover":          {"<span>Bare</span>"},
		care + "?art=book.desc":           {"<span>Old</span>"},
		care + "?art=none&ab=-1":          {"Befunde bei"},
	} {
		code, body := get(t, server, path, "de")
		for _, text := range want {
			if code != http.StatusOK || !strings.Contains(body, text) {
				t.Errorf("%s: %d, no %q", path, code, text)
			}
		}
	}
	for _, lang := range []string{"de", "en"} {
		_, body := get(t, server, care, lang)
		if n := strings.Count(body, `<li class="find">`); n != len(model.BookHintKinds) {
			t.Errorf("%s: %d findings", lang, n)
		}
		if missing := regexp.MustCompile(`>(hint|care|upkeep)\.[a-z.]+<`).FindString(body); missing != "" {
			t.Errorf("%s: no text for %s", lang, missing)
		}
		if n := strings.Count(body, "<form"); n > 1 { // to sign out
			t.Errorf("%s: %d forms", lang, n)
		}
	}
	if _, body := get(t, server, "/wartung", "de"); strings.Contains(body, `<li class="find">`) {
		t.Error("findings of books among those of the music")
	}
	if code, _ := get(t, server, "/hoerbuecher/other/wartung", "de"); code != http.StatusNotFound {
		t.Errorf("another library: %d", code)
	}
}
