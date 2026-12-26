package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/checks"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const joinInbox = "preview/new album"

// joinApp is an app with a release of three tracks and an inbox folder
// that holds all of them, searched and matched.
func joinApp(t *testing.T, folder string) (*app, files.Folders, *repos.Matches) {
	t.Helper()
	a, folders, matches := autoApp(t, folder)
	withFading(t, a, folders, lackingServer(t), 1000)
	for i, title := range []string{"Harbour", "Open Sea", "Fog"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], folder, fmt.Sprintf("track %d.flac", i+1)), model.Tags{
			model.TagAlbum: {"old album"}, model.TagAlbumArtist: {"Old Artist"}, model.TagArtist: {"Old Artist"},
			model.TagTitle: {title}, model.TagTrack: {fmt.Sprint(i + 1)},
		})
	}
	return a, folders, matches
}

// joinSure is makeSure with the three tracks of the release.
func joinSure(t *testing.T, matches *repos.Matches, folder string, match float64) {
	t.Helper()
	makeSure(t, matches, map[string]float64{folder: match})
	f := stored(t, matches)[folder]
	f.Candidates[0].Tracks = 3
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}
}

// partAlbum puts the first two tracks of the release into the folder the
// import would take, with these side files, and into the catalogue.
func partAlbum(t *testing.T, a *app, folders files.Folders, sides ...string) map[string]string {
	t.Helper()
	return partAt(t, a, folders, importTarget, "", sides...)
}

// partAt is partAlbum in a folder of the library, tagged with an album
// artist if one is named.
func partAt(t *testing.T, a *app, folders files.Folders, folder, artist string, sides ...string) map[string]string {
	t.Helper()
	dir := filepath.Join(folders[model.RootLibrary], folder)
	for i, name := range []string{"one.flac", "two.flac"} {
		tags := model.Tags{
			model.TagAlbum: {"Night Ferry"}, model.TagTrack: {fmt.Sprint(i + 1)}, model.TagReleaseID: {testRelease},
			model.TagTitle: {[]string{"Harbour", "Open Sea"}[i]},
		}
		if artist != "" {
			tags[model.TagAlbumArtist] = []string{artist}
		}
		testkit.Audio(t, filepath.Join(dir, name), tags)
	}
	for _, name := range sides {
		content := []byte("mine " + name)
		if model.IsCover(name) {
			content = readable(t)
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		t.Fatal(err)
	}
	if err := repos.NewAlbums(a.db).Put([]model.Entry{checks.Entry(found)}); err != nil {
		t.Fatal(err)
	}
	return testkit.Tree(t, dir)
}

// kanjiServer is lackingServer with an album, no soundtrack, of an artist
// MusicBrainz names in another script and in English.
func kanjiServer(t *testing.T) *httptest.Server {
	t.Helper()
	return renaming(t, strings.NewReplacer(`"secondary-types": ["Soundtrack"]`, `"secondary-types": []`,
		`"name": "Test Duo"}`, `"name": "久石譲", "aliases": [{"locale": "en", "primary": true, "name": "Joe Hisaishi"}]}`))
}

// renaming is lackingServer with its answers changed by names.
func renaming(t *testing.T, names *strings.Replacer) *httptest.Server {
	t.Helper()
	upstream := lackingServer(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, err := http.Get(upstream.URL + r.URL.RequestURI())
		if err != nil {
			t.Error(err)
			return
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Error(err)
		}
		io.WriteString(w, names.Replace(string(body)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// An album keeps the name it has: the tracks it lacks join it under that
// one, the original or the English, though imports write English (E-10).
func TestJoinArtistName(t *testing.T) {
	for _, artist := range []string{"久石譲", "Joe Hisaishi"} {
		t.Run(artist, func(t *testing.T) {
			a, folders, matches := joinApp(t, joinInbox)
			withFading(t, a, folders, kanjiServer(t), 1000)
			searchAll(t, a)
			joinSure(t, matches, joinInbox, 80)
			home := artist + "/[2018] Night Ferry [Limited]"
			partAt(t, a, folders, home, artist)

			got, err := a.inbox.PreviewJoin(context.Background(), joinInbox, testRelease)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.changes.Apply(got.Change.ID); err != nil {
				t.Fatal(err)
			}

			found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: home})
			if err != nil || len(found.Tracks) != 3 {
				t.Fatalf("%d tracks %v, want 3", len(found.Tracks), err)
			}
			for _, track := range found.Tracks {
				if is := track.Tags[model.TagAlbumArtist]; len(is) != 1 || is[0] != artist {
					t.Errorf("%s: %v", track.Place, is)
				}
			}
		})
	}
}

// An album artist that reads the same in both scripts says nothing about the
// album's names: a guest who joins it is written in English (E-10).
func TestJoinGuestName(t *testing.T) {
	a, folders, matches := joinApp(t, joinInbox)
	guest := renaming(t, strings.NewReplacer(`"title": "Fog", "length": 1000,`,
		`"title": "Fog", "length": 1000, "artist-credit": [{"name": "久石譲", "artist": {"id": "eeeeeeee-2222-3333-4444-555555555555",
		  "name": "久石譲", "aliases": [{"locale": "en", "primary": true, "name": "Joe Hisaishi"}]}}],`))
	withFading(t, a, folders, guest, 1000)
	searchAll(t, a)
	joinSure(t, matches, joinInbox, 80)
	partAt(t, a, folders, importTarget, "Test Duo")

	got, err := a.inbox.PreviewJoin(context.Background(), joinInbox, testRelease)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Change.Steps) == 0 {
		t.Fatal("no steps")
	}
	for _, step := range got.Change.Steps {
		if is := step.After[model.TagArtist]; step.Kind == model.StepCopy && step.After != nil && (len(is) != 1 || is[0] != "Joe Hisaishi") {
			t.Errorf("%s: %v", step.To, is)
		}
	}
}

// readable is a small picture.
func readable(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// The name of the cover is taken by a broken file: the new track keeps its
// picture, the only one there is.
func TestJoinBrokenCover(t *testing.T) {
	a, folders, matches := joinApp(t, joinInbox)
	testkit.Pictures(t, filepath.Join(folders[model.RootInbox], joinInbox, "track 3.flac"), 1)
	searchAll(t, a)
	joinSure(t, matches, joinInbox, 80)
	partAlbum(t, a, folders)
	for _, ext := range []string{".jpg", ".png"} {
		if err := os.WriteFile(filepath.Join(folders[model.RootLibrary], importTarget, "cover"+ext), []byte("broken"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	if err := a.do(context.Background(), &out, "preview", []string{"--join", joinInbox}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "- embedded pictures") {
		t.Errorf("the picture is lost:\n%s", &out)
	}
}

// targets lists where the steps of a change put their files, without the
// folder.
func targets(c model.Change) (out []string) {
	for _, step := range c.Steps {
		out = append(out, strings.TrimPrefix(step.To.Rel, c.Folder+"/"))
	}
	return out
}

// Preview, store and undo of a join: only the lacking track comes into the
// album's folder; "kontor undo" takes only that one back (E-10).
func TestJoinEndToEnd(t *testing.T) {
	a, folders, matches := joinApp(t, joinInbox)
	searchAll(t, a)
	joinSure(t, matches, joinInbox, 80)
	watching(t, a)
	old := partAlbum(t, a, folders)

	if err := a.inbox.AskPreview(joinInbox, testRelease, prepare.PreviewJoin, "Else/Where"); !errors.Is(err, prepare.ErrNoThere) {
		t.Errorf("another album: %v, want ErrNoThere", err)
	}
	if err := a.inbox.AskPreview(joinInbox, testRelease, prepare.PreviewJoin, importTarget); err != nil {
		t.Fatal(err)
	}
	id := planned(t, a, joinInbox, 0)
	dir := filepath.Join(folders[model.RootLibrary], importTarget)
	if !maps.Equal(testkit.Tree(t, dir), old) {
		t.Error("a preview changed the album")
	}
	r := resultOf(t, a, joinInbox)
	if r.Joins != importTarget || r.Replaces != "" || r.There == nil || !r.There.Lacks() {
		t.Errorf("results: joins %q, there %+v", r.Joins, r.There)
	}

	if err := a.inbox.AskStore(joinInbox, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the import", func() bool { return done(t, a) == 1 })
	stored, err := a.changes.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	// Fog and the cover the folder brought.
	// Then both leave the inbox.
	if len(stored.Steps) != 4 || len(stored.Joins) != 2 || !strings.Contains(stored.Steps[0].To.Rel, "Fog") {
		t.Fatalf("steps %v, joins %v", targets(stored), stored.Joins)
	}
	unchanged(t, old, testkit.Tree(t, dir))

	if out := kontor(t, "undo", fmt.Sprint(id)); !strings.Contains(out, "taken back") {
		t.Errorf("undo said %q", out)
	}
	if got := testkit.Tree(t, dir); !maps.Equal(got, old) {
		t.Errorf("the album differs after undo: %v", got)
	}
}

// unchanged reports every file of old that is not the same in now.
func unchanged(t *testing.T, old, now map[string]string) {
	t.Helper()
	for path, sum := range old {
		if now[path] != sum {
			t.Errorf("%s changed", path)
		}
	}
}

// --join plans only the lacking track; the others, the cover the album has
// and a log of the same name stay in the inbox. The album's cover lets the
// new track drop its picture.
func TestPreviewJoinCommand(t *testing.T) {
	a, folders, matches := joinApp(t, joinInbox)
	src := filepath.Join(folders[model.RootInbox], joinInbox)
	for _, name := range []string{"track 1.lrc", "track 3.lrc", "Rip.log", "rip.cue"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte("new "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testkit.Pictures(t, filepath.Join(src, "track 3.flac"), 1)
	searchAll(t, a)
	joinSure(t, matches, joinInbox, 80)
	partAlbum(t, a, folders, "cover.png", "rip.log")

	var out bytes.Buffer
	if err := a.do(context.Background(), &out, "preview", []string{"--join", joinInbox}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"joins " + importTarget, "- embedded pictures",
		"stays behind: track 1.flac", "stays behind: track 2.flac", "stays behind: track 1.lrc",
		"stays behind: cover.jpg", "stays behind: Rip.log"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q missing:\n%s", want, &out)
		}
	}
	list, err := a.changes.List(10)
	if err != nil || len(list) != 1 {
		t.Fatalf("%d changes %v", len(list), err)
	}
	got, err := a.changes.Get(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	// The track, its lyrics and the cue sheet, then their originals.
	if len(got.Steps) != 6 {
		t.Errorf("steps %v", targets(got))
	}
}

// A new track gets its own loudness, no values of the album.
func TestJoinTrackLoudnessOnly(t *testing.T) {
	a, folders, matches := joinApp(t, joinInbox)
	a.prep.UseMeter(meter{all: loud})
	searchAll(t, a)
	joinSure(t, matches, joinInbox, 80)
	partAlbum(t, a, folders)

	got, err := a.inbox.PreviewJoin(context.Background(), joinInbox, "")
	if err != nil {
		t.Fatal(err)
	}
	tags := change.Wanted(got.Change)
	if len(tags[model.TagTrackGain]) != 1 || len(tags[model.TagAlbumGain]) != 0 {
		t.Errorf("tags %v", tags)
	}
}

// Nothing lacking is refused, and nothing is stored.
func TestJoinNothingLacks(t *testing.T) {
	a, folders, matches := joinApp(t, joinInbox)
	searchAll(t, a)
	joinSure(t, matches, joinInbox, 80)
	partAlbum(t, a, folders)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], importTarget, "three.flac"),
		model.Tags{model.TagTrack: {"3"}, model.TagReleaseID: {testRelease}})

	if _, err := a.inbox.PreviewJoin(context.Background(), joinInbox, ""); !errors.Is(err, prepare.ErrNothingLacks) {
		t.Errorf("got %v", err)
	}
	if list, err := a.changes.List(10); err != nil || len(list) != 0 {
		t.Errorf("%d changes %v", len(list), err)
	}
}

// auto never completes an album of the library: it waits for the owner.
func TestAutoNeverJoins(t *testing.T) {
	a, folders, matches := joinApp(t, "auto/new album")
	later := searchAll(t, a)
	joinSure(t, matches, "auto/new album", 100)
	partAlbum(t, a, folders)
	library := testkit.Tree(t, folders[model.RootLibrary])

	for range 2 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	list, err := a.changes.List(10)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.State != model.StatePlanned {
			t.Errorf("change %d is %s", c.ID, c.State)
		}
	}
	if !maps.Equal(testkit.Tree(t, folders[model.RootLibrary]), library) {
		t.Error("auto changed the library")
	}
}
