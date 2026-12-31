package albumcare_test

import (
	"maps"
	"os"
	"path"
	"reflect"
	"slices"
	"testing"

	"kontor/internal/checks"
	"kontor/internal/files/audio"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/testkit"
)

func (w *trip) link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(w.path(target), w.path(name)); err != nil {
		t.Fatal(err)
	}
}

func (w *trip) pairOfFog(t *testing.T) {
	t.Helper()
	w.tracks(t, "Ann/Fog", ".flac", 1, 2)
	w.tracks(t, "Bo/Fog", ".mp3", 1, 2)
}

// A link in either album, or on the way to it, leaves both as they are.
func TestTwiceLinks(t *testing.T) {
	for name, change := range map[string]func(*trip){
		"a file of the one to go":   func(w *trip) { w.link(t, "Ann/Fog/1.flac", "Bo/Fog/copy.flac") },
		"a file of the one to stay": func(w *trip) { w.link(t, "Bo/Fog/1.mp3", "Ann/Fog/copy.mp3") },
		"a folder inside":           func(w *trip) { w.link(t, "Cy", "Ann/Fog/more") },
	} {
		w := travel(t)
		w.pairOfFog(t)
		w.beside(t, "Cy/notes.txt", "x")
		change(w)
		w.heard(t)
		now := w.twice(t)
		if len(now.Pairs) != 0 || len(now.Unsure) != 1 || now.Unsure[0].Why != checks.BarLink {
			t.Errorf("%s: %+v %+v", name, now.Pairs, now.Unsure)
		}
	}
}

// A folder that became a link since the scan is one too.
func TestTwiceLinkedFolder(t *testing.T) {
	w := travel(t)
	w.pairOfFog(t)
	w.heard(t)
	if err := os.Rename(w.path("Ann"), w.path("elsewhere")); err != nil {
		t.Fatal(err)
	}
	w.link(t, "elsewhere", "Ann")
	now := w.twice(t)
	if len(now.Pairs) != 0 || len(now.Unsure) != 1 || now.Unsure[0].Why != checks.BarLink {
		t.Errorf("%+v %+v", now.Pairs, now.Unsure)
	}
}

// A link that came after the page was shown stops the change, on either side.
func TestTwiceLinkSince(t *testing.T) {
	for name, link := range map[string][2]string{"stays": {"Bo/Fog/1.mp3", "Ann/Fog/copy.mp3"}, "goes": {"Ann/Fog/1.flac", "Bo/Fog/copy.flac"}} {
		w := travel(t)
		w.pairOfFog(t)
		w.heard(t)
		now := w.twice(t)
		w.link(t, link[0], link[1])

		done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
		if done.Done != 0 || len(done.Skipped) != 1 || done.Skipped[0].Why != "linked" || !w.has("Bo/Fog/1.mp3") {
			t.Errorf("%s: %+v", name, done.Skipped)
		}
	}
}

// damage marks the files of a folder as the nightly check would.
func (w *trip) damage(t *testing.T, folder string, what model.Damage) {
	t.Helper()
	files, err := w.albums.Unchecked(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Folder == folder {
			if err := w.albums.SetChecked(file, what); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A damaged album never stays: the sound one does, whatever its quality, and a
// change asks again.
func TestTwiceDamaged(t *testing.T) {
	w := travel(t)
	w.pairOfFog(t)
	w.heard(t)
	w.damage(t, "Ann/Fog", model.Cut)
	now := w.twice(t)
	if len(now.Pairs) != 1 || now.Pairs[0].Gone.Folders[0] != "Ann/Fog" || now.Pairs[0].Why != checks.ByDamage || now.Pairs[0].Either {
		t.Fatalf("%+v", now.Pairs)
	}

	w.damage(t, "Bo/Fog", model.Holed) // the one to stay, since the page
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 0 || len(done.Skipped) != 1 || done.Skipped[0].Why != "damaged" || !w.has("Ann/Fog/1.flac") {
		t.Errorf("%+v", done.Skipped)
	}

	now = w.twice(t)
	if len(now.Pairs) != 0 || len(now.Unsure) != 1 || now.Unsure[0].Why != checks.BarDamaged {
		t.Errorf("both: %+v %+v", now.Pairs, now.Unsure)
	}
}

func (w *trip) discs(t *testing.T, discs ...string) {
	t.Helper()
	for i, disc := range discs {
		n := []string{"1", "2"}[i]
		w.audio(t, disc+"/"+n+".mp3", model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Ann"}, "DISCNUMBER": {n}, "DISCTOTAL": {"2"}})
	}
}

// Disc 1 in the folder of the album and disc 2 below it are one removal.
func TestTwiceDiscInside(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea", "Ann/Sea/CD2")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.heard(t)
	before := w.tree(t)

	now := w.twice(t)
	if len(now.Pairs) != 1 || len(now.Unsure) != 0 {
		t.Fatalf("%+v %+v", now.Pairs, now.Unsure)
	}
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 || w.has("Ann/Sea") {
		t.Fatalf("%+v", done.Skipped)
	}
	w.back(t, done.Run)
	if got := w.tree(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// The folder above the discs goes as a whole where no other album lies in it.
func TestTwiceAboveDiscs(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea/CD1", "Ann/Sea/CD2")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.beside(t, "Ann/Sea/info.txt", "mine")
	w.beside(t, "Ann/Sea/Scans/back.txt", "scan")
	w.heard(t)
	before := w.tree(t)

	now := w.twice(t)
	if len(now.Pairs) != 1 {
		t.Fatalf("%+v", now.Unsure)
	}
	gone := now.Pairs[0].Gone
	want := []albumcare.Beside{{Folder: "Ann/Sea", Whole: true, Names: []string{"Scans/", "info.txt"}}}
	if !slices.Equal(gone.Goes, []string{"Ann/Sea"}) || !reflect.DeepEqual(gone.Beside, want) || gone.Others != 2 {
		t.Fatalf("%+v", gone)
	}
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 || w.has("Ann/Sea") {
		t.Fatalf("%+v", done.Skipped)
	}
	w.back(t, done.Run)
	if got := w.tree(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// With another album beside the discs only they go, and the rest is told.
func TestTwiceBesideDiscs(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea (Disc 1)", "Ann/Sea (Disc 2)")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.tracks(t, "Ann/Fog", ".mp3", 7)
	w.beside(t, "Ann/artist.txt", "mine")
	w.heard(t)

	now := w.twice(t)
	if len(now.Pairs) != 1 {
		t.Fatalf("%+v", now.Unsure)
	}
	gone := now.Pairs[0].Gone
	if len(gone.Goes) != 2 || !reflect.DeepEqual(gone.Beside, []albumcare.Beside{{Folder: "Ann", Names: []string{"Fog/", "artist.txt"}}}) {
		t.Fatalf("%+v", gone)
	}
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 || !w.has("Ann/artist.txt") || !w.has("Ann/Fog/7.mp3") {
		t.Fatalf("%+v", done.Skipped)
	}
}

// Discs with the name of the album lie in the folder of the artist, which never
// goes, though no other album is in it.
func TestTwiceDiscsAtArtist(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea (Disc 1)", "Ann/Sea (Disc 2)")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.beside(t, "Ann/artist.txt", "mine")
	w.heard(t)

	now := w.twice(t)
	if len(now.Pairs) != 1 {
		t.Fatalf("%+v", now.Unsure)
	}
	gone := now.Pairs[0].Gone
	if len(gone.Goes) != 2 || !reflect.DeepEqual(gone.Beside, []albumcare.Beside{{Folder: "Ann", Names: []string{"artist.txt"}}}) {
		t.Fatalf("%+v", gone)
	}
	if done := w.remove(t, now.ID, albumcare.Pick{Pair: 0}); done.Done != 1 || !w.has("Ann/artist.txt") {
		t.Fatalf("%+v", done.Skipped)
	}
}

// The protected fields of a removed album stay with it and do not move to the
// other copy of its release.
func TestTwiceKeptFields(t *testing.T) {
	w := travel(t)
	for folder, ext := range map[string]string{"Ann/Fog": ".flac", "Bo/Fog": ".mp3"} {
		for _, n := range []string{"1", "2"} {
			w.audio(t, folder+"/"+n+ext, model.Tags{"ALBUM": {"Fog"}, "MUSICBRAINZ_ALBUMID": {"6a1a0a8e-3a3f-4a0f-9a0e-0f6b2b6a1c11"}})
		}
	}
	w.heard(t)
	if err := w.albums.Keep("Bo/Fog", "TITLE"); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"Bo/Fog": {"TITLE"}}
	kept := func(when string) {
		w.heard(t)
		if got, err := w.albums.KeptAll(); err != nil || !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: %v %v", when, got, err)
		}
	}
	kept("before")

	now := w.twice(t)
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 || w.has("Bo/Fog") {
		t.Fatalf("%+v", done.Skipped)
	}
	kept("removed")
	w.back(t, done.Run)
	kept("back")
}

// A rating a player keeps in an MP3 file is told as only there.
func TestTwiceRatingInMP3(t *testing.T) {
	w := travel(t)
	w.pairOfFog(t)
	testkit.Popularimeter(t, w.path("Bo/Fog/1.mp3"), 196)
	w.heard(t)
	w.library.UseRatings(audio.Rated)

	now := w.twice(t)
	if len(now.Pairs) != 1 || now.Pairs[0].Gone.Rated != 1 || now.Pairs[0].Stays.Rated != 0 {
		t.Errorf("%+v", now.Pairs)
	}
}

// removes checks what a removal of the only pair takes and names, does it and
// takes it back.
func (w *trip) removes(t *testing.T, goes []string, beside []albumcare.Beside, stays ...string) {
	t.Helper()
	w.heard(t)
	before := w.tree(t)
	now := w.twice(t)
	if len(now.Pairs) != 1 {
		t.Fatalf("%+v %+v", now.Pairs, now.Unsure)
	}
	gone := now.Pairs[0].Gone
	if !slices.Equal(gone.Goes, goes) || !reflect.DeepEqual(gone.Beside, beside) {
		t.Errorf("goes %q beside %+v", gone.Goes, gone.Beside)
	}

	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 {
		t.Fatalf("%+v", done.Skipped)
	}
	for _, name := range stays {
		if !w.has(name) {
			t.Errorf("%s went", name)
		}
	}
	w.back(t, done.Run)
	if got := w.tree(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// What lies beside a single disc folder goes with it.
func TestTwiceOneDisc(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea/CD1")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.beside(t, "Ann/Sea/info.txt", "mine")
	w.beside(t, "Ann/Sea/Scans/a.txt", "scan")
	w.removes(t, []string{"Ann/Sea"}, []albumcare.Beside{{Folder: "Ann/Sea", Whole: true, Names: []string{"Scans/", "info.txt"}}})
}

// A disc in the folder of the album and one named after it.
func TestTwiceDiscsMixed(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea/CD1", "Ann/Sea (Disc 2)")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.beside(t, "Ann/Sea/info.txt", "mine")
	w.removes(t, []string{"Ann/Sea", "Ann/Sea (Disc 2)"}, []albumcare.Beside{{Folder: "Ann/Sea", Whole: true, Names: []string{"info.txt"}}})
}

// Two folders of an album above its discs go, the folder of the artist never.
func TestTwiceDiscsInTwo(t *testing.T) {
	for _, discs := range [][]string{{"Ann/Sea (Disc 1)/CD1", "Ann/Sea (Disc 2)/CD2"}, {"Ann/Sea/CD1", "Ann/sea/CD2"}} {
		w := travel(t)
		w.discs(t, discs...)
		w.tracks(t, "Bo/Sea", ".flac", 1, 2)
		w.beside(t, "Ann/artist.txt", "mine")
		w.removes(t, []string{path.Dir(discs[0]), path.Dir(discs[1])}, nil, "Ann/artist.txt")
	}
}

// Discs right in a folder that may be the artist's: only they go.
func TestTwiceDiscsNotOwn(t *testing.T) {
	for _, above := range []string{"Ann", "Rock/Ann", "Sea"} {
		w := travel(t)
		w.discs(t, above+"/CD1", above+"/CD2")
		w.tracks(t, "Bo/Sea", ".flac", 1, 2)
		w.beside(t, above+"/artist.txt", "mine")
		w.removes(t, []string{above + "/CD1", above + "/CD2"}, []albumcare.Beside{{Folder: above, Names: []string{"artist.txt"}}}, above+"/artist.txt")
	}
}

// What Kontor left half written keeps the folder above the discs where it is.
func TestTwiceLeftoverAbove(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea/CD1", "Ann/Sea/CD2")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	left := "Ann/Sea/" + model.OwnPrefix + "x.flac"
	w.beside(t, left, "half")
	w.removes(t, []string{"Ann/Sea/CD1", "Ann/Sea/CD2"}, []albumcare.Beside{{Folder: "Ann/Sea", Names: []string{path.Base(left)}}}, left)
}

// The same further down, in a folder that would go with it.
func TestTwiceLeftoverBelow(t *testing.T) {
	w := travel(t)
	w.discs(t, "Ann/Sea/CD1", "Ann/Sea/CD2")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	left := "Ann/Sea/Scans/" + model.OwnPrefix + "x.jpg"
	w.beside(t, left, "half")
	w.removes(t, []string{"Ann/Sea/CD1", "Ann/Sea/CD2"}, []albumcare.Beside{{Folder: "Ann/Sea", Names: []string{"Scans/"}}}, left)
}

// Where the folder above the discs cannot be listed, nobody can say what stays.
func TestTwiceShutAbove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may read all")
	}
	w := travel(t)
	w.discs(t, "Ann/Sea/CD1", "Ann/Sea/CD2")
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.beside(t, "Ann/Sea/info.txt", "mine")
	w.heard(t)
	if err := os.Chmod(w.path("Ann/Sea"), 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(w.path("Ann/Sea"), 0o755) })

	now := w.twice(t)
	if len(now.Pairs) != 0 || len(now.Unsure) != 1 || now.Unsure[0].Why != checks.BarShut {
		t.Errorf("%+v %+v", now.Pairs, now.Unsure)
	}
}

// A damaged album that goes may hold sound titles better than those that stay.
func TestTwiceTakesBetter(t *testing.T) {
	for name, c := range map[string]struct {
		damaged []string
		want    bool
	}{"one sound title left": {[]string{"1.flac"}, true}, "all damaged": {[]string{"1.flac", "2.flac"}, false}} {
		w := travel(t)
		w.pairOfFog(t)
		w.heard(t)
		files, err := w.albums.Unchecked(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if file.Folder == "Ann/Fog" && slices.Contains(c.damaged, file.Name) {
				if err := w.albums.SetChecked(file, model.Cut); err != nil {
					t.Fatal(err)
				}
			}
		}
		now := w.twice(t)
		if len(now.Pairs) != 1 || now.Pairs[0].Why != checks.ByDamage || now.Pairs[0].TakesBetter != c.want {
			t.Errorf("%s: %+v", name, now.Pairs)
		}
	}
}

// What Kontor left half written in an album keeps it from going: no step takes
// the file. It may stay, and the other go.
func TestTwiceLeftoverInAlbum(t *testing.T) {
	for _, below := range []string{"/", "/Scans/"} {
		left := below + model.OwnPrefix + "x.jpg"
		w := travel(t)
		w.pairOfFog(t)
		w.beside(t, "Bo/Fog"+left, "half")
		w.heard(t)
		now := w.twice(t)
		if len(now.Pairs) != 0 || len(now.Unsure) != 1 || now.Unsure[0].Why != checks.BarLeft {
			t.Errorf("in the one to go %s: %+v %+v", below, now.Pairs, now.Unsure)
		}

		w = travel(t)
		w.pairOfFog(t)
		w.beside(t, "Ann/Fog"+left, "half")
		w.removes(t, []string{"Bo/Fog"}, nil, "Ann/Fog"+left)
	}
}
