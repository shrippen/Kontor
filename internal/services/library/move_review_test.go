package library_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/library"
	"kontor/internal/settings"
)

// discRules name a disc folder of their own.
func discRules(t *testing.T) *paths.Rules {
	t.Helper()
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/Disc $disc/$track - $title"}}})
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// scanned reads the library into the catalogue.
func (w *trip) scanned(t *testing.T) {
	t.Helper()
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// protect gives the album in a folder all that Kontor keeps by folder.
func (w *trip) protect(t *testing.T, folder string) {
	t.Helper()
	for _, query := range []string{
		"INSERT INTO album_notes (folder, added, source) VALUES (?, 7, 'MusicBrainz')",
		"INSERT INTO kept_fields (folder, tag) VALUES (?, 'GENRE')",
		"INSERT INTO picked (folder) VALUES (?)",
		"INSERT INTO revised_hidden (folder, changes) VALUES (?, '[]')",
		"INSERT INTO revised (folder, asked, due, changes) VALUES (?, 1, 2, '[]')",
		"INSERT INTO compared (folder, release, asked) VALUES (?, '{}', 3)",
		"INSERT INTO picture_looks (owner, looked, missed, left_out) VALUES ('album:' || ?, 1, '', 0)",
	} {
		if _, err := w.db.Exec(query, folder); err != nil {
			t.Fatal(err)
		}
	}
}

// keptAt are the folders with a protected field.
func (w *trip) keptAt(t *testing.T) []string {
	t.Helper()
	const query = "SELECT folder FROM kept_fields ORDER BY folder"
	var out []string
	for _, line := range w.rows(t, query) {
		out = append(out, strings.TrimPrefix(line, query+" "))
	}
	return out
}

// moveBack moves, checks the files and the protected folders, and takes all
// back to what it was.
func (w *trip) moveBack(t *testing.T, files, kept []string) {
	t.Helper()
	before := w.state(t)
	done := w.move(t)
	if len(done.Skipped) > 0 {
		t.Fatalf("skipped %+v", done.Skipped)
	}
	if got := w.files(t); !slices.Equal(got, slices.Sorted(slices.Values(files))) {
		t.Errorf("files\n%s", strings.Join(got, "\n"))
	}
	if got := w.keptAt(t); !slices.Equal(got, kept) {
		t.Errorf("protected %q, want %q", got, kept)
	}
	w.back(t, done.Run)
	differ(t, w.state(t), before)
}

// What lies in a disc folder goes with its tracks into the disc folder of the
// rules, and what Kontor knows of it too.
func TestMoveDiscFolders(t *testing.T) {
	w := travelBy(t, discRules(t))
	w.audio(t, "Cy/Old/CD1/1.flac", tagsOf("Cy", "Big", "2004", "1", "1", "Left"))
	w.audio(t, "Cy/Old/CD2/2.flac", tagsOf("Cy", "Big", "2004", "2", "1", "Right"))
	for _, name := range []string{"CD1/1.lrc", "CD1/cover.jpg", "CD1/notes.txt", "CD1/Scans/back.jpg", "big.cue"} {
		w.put(t, "Cy/Old/"+name)
	}
	w.scanned(t)
	w.protect(t, "Cy/Old/CD1")

	w.moveBack(t, []string{
		"Cy/Big/Disc 01/01 - Left.flac", "Cy/Big/Disc 01/01 - Left.lrc", "Cy/Big/Disc 01/cover.jpg", "Cy/Big/Disc 01/notes.txt",
		"Cy/Big/Disc 01/Scans/back.jpg", "Cy/Big/Disc 02/01 - Right.flac", "Cy/Big/big.cue",
	}, []string{"Cy/Big/Disc 01"})
}

// Two discs flat in one folder: each disc folder gets what Kontor knows of it.
func TestMoveFlatDiscs(t *testing.T) {
	w := travelBy(t, discRules(t))
	w.audio(t, "Cy/Old/1.flac", tagsOf("Cy", "Big", "2004", "1", "1", "Left"))
	w.audio(t, "Cy/Old/2.flac", tagsOf("Cy", "Big", "2004", "2", "1", "Right"))
	w.put(t, "Cy/Old/2.lrc")
	w.scanned(t)
	w.protect(t, "Cy/Old")

	w.moveBack(t, []string{"Cy/Big/Disc 01/01 - Left.flac", "Cy/Big/Disc 02/01 - Right.flac", "Cy/Big/Disc 02/01 - Right.lrc"},
		[]string{"Cy/Big/Disc 01", "Cy/Big/Disc 02"})
}

// left is why each album of the preview of a move stays, with what is in the
// way.
func (w *trip) left(t *testing.T) []string {
	t.Helper()
	preview := w.preview(t)
	if len(preview.Moves) > 0 {
		t.Errorf("moves %+v", preview.Moves)
	}
	var out []string
	for _, skip := range preview.Skipped {
		out = append(out, skip.Folder+" "+string(skip.Why)+" "+skip.Other)
	}
	slices.Sort(out)
	return out
}

// What has no one place in the disc folders of the rules leaves the album out.
func TestMoveDiscsLeftOut(t *testing.T) {
	w := travelBy(t, discRules(t))
	track := func(rel, album, disc, number string) {
		w.audio(t, rel, tagsOf("Cy", album, "2004", disc, number, "One"))
	}
	// A cover of two discs that lie flat would be of neither disc folder.
	track("flat/1.flac", "Flat", "1", "1")
	track("flat/2.flac", "Flat", "2", "1")
	w.put(t, "flat/cover.jpg")
	// Two folders into one: what is known of them could not be told apart again.
	track("one/CD1/1.flac", "One", "1", "1")
	track("one/CD2/2.flac", "One", "1", "2")
	// A folder that would become the other one of the album.
	track("Cy/Swap/Disc 1/1.flac", "Swap", "2", "1")
	track("Cy/Swap/Disc 02/2.flac", "Swap", "1", "2")
	w.scanned(t)

	want := []string{"Cy/Swap merged Disc 1", "flat divided cover.jpg", "one merged CD2"}
	if got := w.left(t); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
}

// A new name that a file keeps is refused in the preview.
func TestMoveNameKept(t *testing.T) {
	w := travel(t)
	for _, name := range []string{"01.01 - One.flac", "copy.flac"} {
		w.audio(t, "Ann/[2001] Fog/"+name, tagsOf("Ann", "Fog", "2001", "1", "1", "One"))
	}
	w.audio(t, "Ann/[2001] Rain/01 One.flac", tagsOf("Ann", "Rain", "2001", "1", "1", "One"))
	w.put(t, "Ann/[2001] Rain/01 One.lrc")
	w.put(t, "Ann/[2001] Rain/01.01 - One.lrc")
	w.scanned(t)

	want := []string{"Ann/[2001] Fog names 01.01 - One.flac", "Ann/[2001] Rain names 01.01 - One.lrc"}
	if got := w.left(t); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
}

// Of two folders of an artist that become one, one picture goes there; the
// preview says of the other that it stays.
func TestMoveTwoPictures(t *testing.T) {
	w := travel(t)
	w.audio(t, "AC-DC/a/1.flac", tagsOf("AC/DC", "Ball", "1990", "1", "1", "One"))
	w.audio(t, "ACDC/b/1.flac", tagsOf("AC/DC", "Jack", "1991", "1", "1", "One"))
	w.put(t, "AC-DC/artist.jpg")
	w.put(t, "ACDC/artist.jpg")
	w.scanned(t)

	preview := w.preview(t)
	var told []string
	for _, move := range preview.Moves {
		told = append(told, strings.Join(move.Picture, ",")+"|"+strings.Join(move.Stays, ","))
	}
	if want := []string{"artist.jpg|", "|artist.jpg"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	w.stage(t, library.StageDone)
	if got := w.files(t); !slices.Contains(got, "AC_DC/artist.jpg") || !slices.Contains(got, "ACDC/artist.jpg") {
		t.Errorf("files %q", got)
	}
}

// Lyrics that two tracks could take go to the same one every time.
func TestMoveSameStem(t *testing.T) {
	w := travel(t)
	w.audio(t, "a/1.flac", tagsOf("Ann", "Fog", "2001", "1", "1", "One"))
	w.audio(t, "a/1.mp3", tagsOf("Ann", "Fog", "2001", "1", "2", "Two"))
	w.put(t, "a/1.lrc")
	w.scanned(t)

	for range 30 {
		var to []string
		for _, move := range w.preview(t).Moves {
			for _, f := range move.Files {
				if f.Kind == library.MovedLyrics {
					to = append(to, f.To)
				}
			}
		}
		if want := []string{"01.01 - One.lrc"}; !slices.Equal(to, want) {
			t.Fatalf("lyrics go to %q, want %q", to, want)
		}
	}
}

// An empty folder stays behind, and the preview says so.
func TestMoveEmptyFolder(t *testing.T) {
	w := travel(t)
	w.audio(t, "x/y/1.flac", tagsOf("Ann", "Fog", "2001", "1", "1", "One"))
	if err := os.MkdirAll(w.path("x/y/Scans/Back"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.scanned(t)

	moves := w.preview(t).Moves
	if len(moves) != 1 || !slices.Equal(moves[0].Empty, []string{"Scans"}) {
		t.Errorf("moves %+v", moves)
	}
}

// The form for many albums names the tag that holds what a field lacks, as
// that of one album does.
func TestManyFormAlso(t *testing.T) {
	w := travel(t)
	w.audio(t, "a/1.flac", model.Tags{"ALBUM": {"Fog"}, "YEAR": {"1999"}})
	w.scanned(t)
	if err := w.library.Pick([]string{"a"}, library.PickAlbums); err != nil {
		t.Fatal(err)
	}

	form, err := w.library.ManyForm()
	if err != nil {
		t.Fatal(err)
	}
	also := map[string]string{}
	for _, field := range form.Fields {
		also[field.Name] = field.Also
	}
	if also["DATE"] != "YEAR" {
		t.Errorf("also %q", also)
	}
}
