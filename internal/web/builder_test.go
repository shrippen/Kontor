package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

type builtReply struct {
	Text  string             `json:"text"`
	Rules []model.RuleBlocks `json:"rules"`
	HTML  string             `json:"html"`
}

// The builder reads a section, writes changed rules back into it and shows
// them and what they do, for music and for books.
func TestPathBuilder(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"<i>A</i>"}, "DATE": {"2001"}}
	entry := model.Entry{Album: model.Album{Folder: "Ann/[2001] Fog", Artist: "Ann", Title: "Fog", Tracks: 1}, Tracks: []model.TrackRow{{Name: "x.flac", Track: model.Track{Tags: tags}}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	build := func(ask any) (int, builtReply) {
		t.Helper()
		data, err := json.Marshal(ask)
		if err != nil {
			t.Fatal(err)
		}
		code, body := send(t, server.URL, tokens[server], "/einstellungen/pfade/bausteine", "", url.Values{"modell": {string(data)}})
		var out builtReply
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err, body)
			}
		}
		return code, out
	}

	const section = "paths:\n  rules:\n    - path: $albumartist/[$year] $album/$title\n"
	_, got := build(map[string]any{"words": "music", "section": section})
	if got.Text != section || len(got.Rules) != 1 {
		t.Fatal(got)
	}
	inOrder(t, got.HTML, "Regel 1", "Gilt für alle anderen Alben", "Ordner 1", "Albumkünstler", "Ordner 2", "Datei", "Titel",
		"Vorschau", `<span class="dir">Ann/</span>`, `[2001] Fog`, "&lt;i&gt;A&lt;_i&gt;.flac", "Regel 1", "erfunden")

	// A changed block changes the text and the preview.
	got.Rules[0].Levels[1] = got.Rules[0].Levels[1][len(got.Rules[0].Levels[1])-1:]
	_, changed := build(map[string]any{"words": "music", "section": section, "rules": got.Rules})
	if !strings.Contains(changed.Text, "path: '$albumartist/$album/$title'") || strings.Contains(changed.HTML, "[2001] Fog") {
		t.Error(changed.Text, changed.HTML)
	}

	// What does not work is said where it is.
	_, wrong := build(map[string]any{"words": "music", "section": "rules: [{path: '$nonsense/$title'}]"})
	if !strings.Contains(wrong.HTML, "unknown field $nonsense") || strings.Contains(wrong.HTML, `class="dirtree"`) {
		t.Error(wrong.HTML)
	}
	if _, unread := build(map[string]any{"words": "music", "section": "rules: {"}); !strings.Contains(unread.HTML, "keine Liste von Regeln") {
		t.Error(unread.HTML)
	}

	// A field in use is not offered again, and a new condition takes a free
	// one; controls are named by their field, as the answer sorts them.
	_, used := build(map[string]any{"words": "music", "section": "rules:\n  - when: {albumtypes: a, comp: '1'}\n    path: a/$title\n  - path: b/$title\n"})
	for _, want := range []string{`data-key="ch-0-albumtypes"`, `data-key="ch-0-comp"`, `data-field="albumartist"`} {
		if !strings.Contains(used.HTML, want) {
			t.Errorf("no %q in %s", want, used.HTML)
		}
	}
	if n := strings.Count(used.HTML, `<option value="comp"`); n != 1 {
		t.Errorf("comp offered %d times, want 1", n)
	}

	// No brackets is not the default brackets.
	_, bare := build(map[string]any{"words": "music", "section": "rules:\n  - path: a/$title%aunique{album,year,}\n"})
	inOrder(t, bare.HTML, `data-set="brackets"`, "checked", "keine Klammern")

	// Books name their own fields and show made-up ones.
	_, books := build(map[string]any{"words": "books", "section": "rules:\n  - path: $author/$title%aunique{}/$title\n"})
	inOrder(t, books.HTML, "unknown function", "Autor")
	_, books = build(map[string]any{"words": "books", "section": "rules:\n  - path: $author/$series/$title\n"})
	inOrder(t, books.HTML, "Autor", "Reihe", "Nele Deich", "Band einer Reihe")

	if code, _ := build(map[string]any{"words": "films", "section": section}); code != http.StatusBadRequest {
		t.Error(code)
	}
}

// An example whose folder is taken says so, as on the page of the rules.
func TestPathBuilderTaken(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for _, title := range []string{"Fog", "Sea"} {
		tags := model.Tags{"ALBUM": {title}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}}
		entries = append(entries, model.Entry{Album: model.Album{Folder: "Ann/" + title, Artist: "Ann", Title: title, Tracks: 1}, Tracks: []model.TrackRow{{Name: "x.flac", Track: model.Track{Tags: tags}}}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	ask, err := json.Marshal(map[string]any{"words": "music", "section": "rules: [{path: $albumartist/$title}]"})
	if err != nil {
		t.Fatal(err)
	}
	_, body := send(t, server.URL, tokens[server], "/einstellungen/pfade/bausteine", "", url.Values{"modell": {string(ask)}})
	var got builtReply
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err, body)
	}
	inOrder(t, got.HTML, "Vorschau", `data-state="failed">belegt</span>`)
}

// Every field and function of both vocabularies has a name in both languages.
func TestPathNames(t *testing.T) {
	lib := library.New(repos.NewAlbums(testkit.Database(t)), repos.NewMark(testkit.Database(t)), nil, rules(t))
	for _, words := range []model.PathWords{model.MusicWords, model.BookWords} {
		built, err := lib.Build(words, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, f := range built.Fields {
			keys = append(keys, "path.field."+f.Name)
		}
		for _, f := range built.Funcs {
			keys = append(keys, "path.fn."+f, "path.fn."+f+".example")
		}
		for _, key := range keys {
			for _, lang := range []i18n.Lang{i18n.German, "en"} {
				if i18n.T(lang, key) == key {
					t.Errorf("%s: no %s", lang, key)
				}
			}
		}
	}
}

// A "<<" key is no fault of the rules: they hold, only the builder leaves them.
func TestPathBuilderMerge(t *testing.T) {
	d := testkit.Database(t)
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t)))

	const merged = "rules:\n  - &r {when: {comp: \"1\"}, path: a/$title}\n  - <<: *r\n    path: b/$title\n  - path: c/$title\n"
	ask, err := json.Marshal(map[string]any{"words": "music", "section": merged, "rules": []model.RuleBlocks{{From: 2, Path: "d/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, body := send(t, server.URL, tokens[server], "/einstellungen/pfade/bausteine", "", url.Values{"modell": {string(ask)}})
	var got builtReply
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err, body)
	}

	if got.Text != merged {
		t.Errorf("the text is changed:\n%s", got.Text)
	}
	inOrder(t, got.HTML, "Der Baukasten kann Regeln mit", "als Text")
	if strings.Contains(got.HTML, "So gehen die Regeln nicht") {
		t.Error("the rules are called wrong")
	}
}
