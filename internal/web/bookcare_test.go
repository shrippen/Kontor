package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// careBooks stores books that need each thing there is a hint for.
func careBooks(t *testing.T, store *repos.Books) {
	t.Helper()
	put := func(folder string, change func(*model.BookEntry)) {
		book := model.BookEntry{Folder: folder, Format: "m4b", Audio: 1, Color: "#336699", Book: model.Book{Title: folder[strings.Index(folder, "/")+1:], Authors: []string{"Ann"}, ASIN: "B01"}}
		change(&book)
		if err := store.Put(book); err != nil {
			t.Fatal(err)
		}
	}
	audio := func(names ...string) (out []model.BookFile) {
		for _, name := range names {
			out = append(out, model.BookFile{File: model.File{Name: name}})
		}
		return out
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
	put("Ann/Twice", func(b *model.BookEntry) { b.Audio, b.Files = 2, audio("CD1/1.m4b", "CD2/1.m4b") })
	put("Ann/Torn", func(b *model.BookEntry) { b.Audio, b.Broken, b.Format, b.Files = 2, 1, "mp3", audio("1.mp3", "2.mp3") })
	put("Ann/Right", func(*model.BookEntry) {})
	put("Ann/Right/Inner", func(b *model.BookEntry) { b.Title = "Inner" })
	put("Ann/Bytes\xfc", func(b *model.BookEntry) { b.Audio, b.Format, b.Title = 2, "mp3", "Bytes" })
	put("Ann/Half", func(b *model.BookEntry) { b.Audio, b.Format, b.Title = 2, "mp3", "Fog" })
	put(".", func(b *model.BookEntry) { b.Title = "Top" })
}

// The maintenance of audiobooks: each finding with its texts, long lists in
// pages, every book linked, nothing to press. That of the music has none of it.
func TestBookCare(t *testing.T) {
	d := testkit.Database(t)
	const name = "Novels & Plays"
	keep(t, bookFolders, d, map[string]files.Folders{name: testkit.Folders(t)})
	// Before the books: the scan finds none of them.
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	careBooks(t, repos.NewBooks(d, name))

	const care = "/hoerbuecher/Novels%20&%20Plays/wartung"
	for path, want := range map[string][]string{
		care:                              {`aria-current="true">Hörbücher`, "gelesene Bücher: 1<", "?art=book.asin#liste"},
		"/hoerbuecher/Novels%20&%20Plays": {`/wartung">Wartung</a>`},
		"/wartung":                        {`/wartung">Hörbücher`},
		care + "?art=book.asin":           {`/buch/Ann/%23000%20%3Cb%3E%3F">`, "#000 &lt;b&gt;?</a>", "ab=200#liste", `aria-current="true"`},
		care + "?art=book.asin&ab=400":    {"#499 &lt;b&gt;?</a>"},
		care + "?art=book.asin&ab=9999":   {"#499 &lt;b&gt;?</a>", "ab=200#liste"},
		care + "?art=book.files":          {"1.234", "Gemischt"},
		care + "?art=book.several":        {"<span>Twice</span>"},
		care + "?art=book.broken":         {"<span>Torn</span>"},
		care + "?art=book.nested":         {">Top</a>", "direkt in der Bibliothek"},
		care + "?art=book.holds":          {"<span>Right</span>"},
		care + "?art=book.occupied":       {"<span>Half</span>", "Teile eines Buchs"},
		care + "?art=book.name":           {">Bytes</a>"},
		care + "?art=book.folder":         {"<span>01.01 - Fog</span>", "<span>Fog</span>", ">belegt<"},
		care + "?art=book.nopath":         {"<span>Lone</span>"},
		care + "?art=book.cover":          {"<span>Bare</span>"},
		care + "?art=book.desc":           {"<span>Old</span>"},
		care + "?art=none&ab=-1":          {`id="liste"`},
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
		if n := len(regexp.MustCompile(`<li><a href="[^"]*\?art=book\.[a-z]+#liste"`).FindAllString(body, -1)); n != len(model.BookHintKinds) {
			t.Errorf("%s: %d findings", lang, n)
		}
		if missing := regexp.MustCompile(`>(hint|care|upkeep)\.[a-z.]+<`).FindString(body); missing != "" {
			t.Errorf("%s: no text for %s", lang, missing)
		}
		_, plain := get(t, server, care+"?art=book.asin", lang)
		if n := strings.Count(plain, "<form"); n > 2 { // to sign out: in the header, under "more"
			t.Errorf("%s: %d forms", lang, n)
		}
	}
	if _, body := get(t, server, "/wartung", "de"); strings.Contains(body, "?art=book.asin") {
		t.Error("findings of books among those of the music")
	}
	if code, _ := get(t, server, "/hoerbuecher/other/wartung", "de"); code != http.StatusNotFound {
		t.Errorf("another library: %d", code)
	}
}

// A library nobody has read yet is not one without faults.
func TestBookCareEmpty(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"novels": testkit.Folders(t)})
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	if _, body := get(t, server, "/hoerbuecher/novels/wartung", "de"); strings.Contains(body, "Nichts zu tun") || !strings.Contains(body, "Noch kein Buch eingelesen") {
		t.Error("nothing to do")
	}
}

// A library without faults says so of itself: its page never lists albums.
func TestBookCareNone(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"novels": testkit.Folders(t)})
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	if err := repos.NewBooks(d, "novels").Put(model.BookEntry{Folder: "Ann/Fog", Audio: 1, Format: "m4b", Color: "#336699", Book: model.Book{Title: "Fog", Authors: []string{"Ann"}, ASIN: "B01"}}); err != nil {
		t.Fatal(err)
	}
	for lang, says := range map[string]string{"de": "Bei diesen Hörbüchern ist nichts zu tun.", "en": "Nothing to do for these audiobooks."} {
		if _, body := get(t, server, "/hoerbuecher/novels/wartung", lang); !strings.Contains(body, `<p class="sub">`+says+`</p>`) {
			t.Errorf("%s: no %q in\n%s", lang, says, body)
		}
	}
}

// While the scan has not looked, nothing is said of moving books, nor that
// nothing is to do.
func TestBookCarePartial(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookServices, d, books.New([]books.Library{{Name: "novels", Folders: testkit.Folders(t), Books: repos.NewBooks(d, "novels"), Marks: repos.NewMark(d).Of("novels"), Paths: bookRules()}}))
	if err := repos.NewBooks(d, "novels").Put(model.BookEntry{Folder: "x", Audio: 2, Format: "mp3", Color: "#336699", Book: model.Book{Title: "Fog", Authors: []string{"Ann"}, ASIN: "B01"}}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	if _, body := get(t, server, "/hoerbuecher/novels/wartung", "de"); !strings.Contains(body, "noch nicht alle Ordner") || strings.Contains(body, "Nichts zu tun") || strings.Contains(body, `<li class="find">`) {
		t.Error("told to move a book")
	}
}

// What an owner would lose by following the advice to the letter is said.
func TestBookCareAdvice(t *testing.T) {
	for key, want := range map[string]string{
		"hint.book.cover.text": "kein Bild, das es zeigen kann", "hint.book.folder.text": "Dort, darin oder darüber liegt", "hint.book.desc.text": "bevor du",
	} {
		if text := i18n.T(i18n.German, key); !strings.Contains(text, want) {
			t.Errorf("%s: %q", key, text)
		}
	}
}
