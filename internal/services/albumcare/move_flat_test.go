package albumcare_test

import (
	"fmt"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/paths"
	"kontor/internal/testkit"
)

// flatAlbum is two discs flat in one folder, with all that may lie beside them.
func flatAlbum(t *testing.T, folder string) *trip {
	t.Helper()
	w := travelBy(t, discRules(t))
	w.audio(t, folder+"/1.flac", tagsOf("Cy", "Big", "2004", "1", "1", "Left"))
	w.audio(t, folder+"/2.flac", tagsOf("Cy", "Big", "2004", "2", "1", "Right"))
	for _, name := range []string{"1.lrc", "2.txt", "cover.jpg", "rip.log", "rip.cue", "booklet.pdf", "disc2.png", "Scans/cover.jpg"} {
		w.put(t, folder+"/"+name)
	}
	w.scanned(t)
	w.protect(t, folder)
	w.noteTrack(t, folder, "2.flac")
	return w
}

// noteTrack gives a track what Kontor keeps by folder and name.
func (w *trip) noteTrack(t *testing.T, folder, name string) {
	t.Helper()
	for _, query := range []string{
		"INSERT INTO track_notes (folder, name, instrumental) VALUES (?, ?, 1)",
		"INSERT INTO checked (folder, name, size, changed, damage) VALUES (?, ?, 1, 2, '')",
		"INSERT INTO prints (folder, name, size, changed, length_ms, items) VALUES (?, ?, 1, 2, 3, x'00')",
		"INSERT INTO doubles (grp, key, folder, name) VALUES (1, 'k', ?, ?)",
	} {
		if _, err := w.db.Exec(query, folder, name); err != nil {
			t.Fatal(err)
		}
	}
}

// flatMoved is flatAlbum where the rules want it: what an import places goes
// with the first disc, the rest above the discs.
var flatMoved = []string{
	"Cy/Big/Disc 01/01 - Left.flac", "Cy/Big/Disc 01/01 - Left.lrc", "Cy/Big/Disc 01/cover.jpg", "Cy/Big/Disc 01/rip.cue",
	"Cy/Big/Disc 01/rip.log", "Cy/Big/Disc 02/01 - Right.flac", "Cy/Big/Disc 02/01 - Right.txt",
	"Cy/Big/Scans/cover.jpg", "Cy/Big/booklet.pdf", "Cy/Big/disc2.png",
}

// flatFolders are a folder to leave and one that is named as wanted already.
var flatFolders = []string{"Cy/Old", "Cy/Big"}

func TestMoveFlatDiscsSides(t *testing.T) {
	for _, folder := range flatFolders {
		t.Run(folder, func(t *testing.T) {
			w := flatAlbum(t, folder)

			var targets []string
			for _, move := range w.preview(t).Moves {
				for _, f := range move.Files {
					targets = append(targets, move.To+"/"+f.To)
				}
			}
			want := flatMoved
			if folder == "Cy/Big" { // what stays is no target
				want = flatMoved[:7]
			}
			slices.Sort(targets)
			if !slices.Equal(targets, want) {
				t.Fatalf("preview %q", targets)
			}

			w.moveBack(t, flatMoved, []string{"Cy/Big/Disc 01", "Cy/Big/Disc 02"})
		})
	}
}

// Moved apart, the album lies where the rules want it.
func TestMoveFlatDiscsSettled(t *testing.T) {
	w := flatAlbum(t, "Cy/Old")
	if done := w.move(t); len(done.Skipped) > 0 {
		t.Fatalf("skipped %+v", done.Skipped)
	}
	if preview := w.preview(t); len(preview.Moves) > 0 || len(preview.Skipped) > 0 {
		t.Errorf("moves %+v %+v", preview.Moves, preview.Skipped)
	}
}

// What has no one disc keeps the album where it is.
func TestMoveFlatDiscsUnclear(t *testing.T) {
	w := travelBy(t, discRules(t))
	track := func(rel, album, disc, title string) {
		w.audio(t, rel, tagsOf("Cy", album, "2004", disc, "1", title))
	}
	track("unnumbered/1.flac", "Unnumbered", "", "One")
	track("unnumbered/2.flac", "Unnumbered", "2", "Two")
	// Lyrics of a track on each disc.
	track("shared/1.flac", "Shared", "1", "One")
	track("shared/1.mp3", "Shared", "2", "Two")
	w.put(t, "shared/1.lrc")
	// The place of the log is taken.
	track("taken/1.flac", "Taken", "1", "One")
	track("taken/2.flac", "Taken", "2", "Two")
	w.put(t, "taken/rip.log")
	w.put(t, "taken/Disc 01/rip.log")
	w.scanned(t)

	want := []string{"shared divided 1.lrc", "taken names Disc 01/rip.log", "unnumbered divided 1.flac"}
	if got := w.left(t); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
}

// flatSteps is the number of files flatAlbum moves out of its folder.
var flatSteps = map[string]int{"Cy/Old": 10, "Cy/Big": 7}

// An error at any step leaves the tree as it was.
func TestMoveFlatDiscsError(t *testing.T) {
	for folder, steps := range flatSteps {
		for at := range steps {
			t.Run(fmt.Sprint(folder, " ", at), func(t *testing.T) {
				w := flatAlbum(t, folder)
				before := w.state(t)
				w.before = func(n int) error {
					if n == at {
						return testkit.ErrFail
					}
					return nil
				}
				if done := w.move(t); len(done.Skipped) != 1 {
					t.Fatalf("skipped %+v", done.Skipped)
				}
				differ(t, w.state(t), before)
			})
		}
	}
}

// A crash before or after any step: the start finishes the album, and it can
// be taken back.
func TestMoveFlatDiscsCrash(t *testing.T) { crashEverywhere(t, unread) }

// So too if the library is read before the start: the catalogue then knows the
// tracks that moved at their new places only.
func TestMoveFlatDiscsCrashRead(t *testing.T) { crashEverywhere(t, readBetween) }

// moment is when the program dies, seen from the step.
type moment string

const (
	ahead  moment = "before"
	behind moment = "after"
)

// between is what happens from the crash to the start.
type between int

const (
	unread between = iota
	readBetween
)

func crashEverywhere(t *testing.T, then between) {
	for folder, steps := range flatSteps {
		for at := range steps {
			for _, when := range []moment{ahead, behind} {
				t.Run(fmt.Sprint(folder, " ", when, " ", at), func(t *testing.T) { crashMoving(t, folder, at, when, then) })
			}
		}
	}
}

func crashMoving(t *testing.T, folder string, at int, when moment, then between) {
	w := flatAlbum(t, folder)
	// A scan drops what MusicBrainz was found to say, move or not.
	if _, err := w.db.Exec("DELETE FROM revised"); err != nil {
		t.Fatal(err)
	}
	before := w.state(t)
	died := make(chan struct{})
	die := func(n int) {
		if n == at {
			close(died)
			runtime.Goexit()
		}
	}
	if when == ahead {
		w.before = func(n int) error { die(n); return nil }
	} else {
		w.step = die
	}
	if err := w.library.AskRun(w.preview(t).ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-died:
	case <-time.After(editWait):
		t.Fatal("no such step")
	}

	w.before, w.step = nil, nil
	if then == readBetween {
		w.scanned(t)
	}
	w.start(t)
	if left, err := w.library.Unfinished(); err != nil || left.Waiting != 0 {
		t.Fatalf("left %+v %v", left, err)
	}
	if got := w.files(t); !slices.Equal(got, flatMoved) {
		t.Errorf("files %q", got)
	}
	if got, want := w.keptAt(t), []string{"Cy/Big/Disc 01", "Cy/Big/Disc 02"}; !slices.Equal(got, want) {
		t.Errorf("protected %q, want %q", got, want)
	}
	w.back(t, 1)
	differ(t, w.state(t), before)
}

// discs puts a track of each of these discs of one album, and the files beside.
func discs(t *testing.T, tracks map[string]string, others ...string) *trip {
	t.Helper()
	w := travelBy(t, discRules(t))
	for rel, disc := range tracks {
		w.audio(t, rel, tagsOf("Cy", "Big", "2004", disc, "1", "One"))
	}
	for _, name := range others {
		w.put(t, name)
	}
	w.scanned(t)
	return w
}

// What an import places goes to the first disc of the album, also from a
// folder that holds later ones.
func TestMoveFlatDiscsLater(t *testing.T) {
	tracks := map[string]string{"Cy/Old/CD1/1.flac": "1", "Cy/Old/2.flac": "2", "Cy/Old/3.flac": "3"}
	w := discs(t, tracks, "Cy/Old/cover.jpg", "Cy/Old/rip.cue")
	w.moveBack(t, []string{
		"Cy/Big/Disc 01/01 - One.flac", "Cy/Big/Disc 01/cover.jpg", "Cy/Big/Disc 01/rip.cue",
		"Cy/Big/Disc 02/01 - One.flac", "Cy/Big/Disc 03/01 - One.flac",
	}, nil)

	w = discs(t, tracks, "Cy/Old/cover.jpg", "Cy/Old/CD1/cover.jpg")
	want := []string{"Cy/Old names Disc 01/cover.jpg"}
	if got := w.left(t); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
}

// What is left of a parted folder below the album goes to the album's folder.
func TestMoveFlatDiscsBelow(t *testing.T) {
	w := discs(t, map[string]string{"Cy/Old/CD1/1.flac": "1", "Cy/Old/CD1/2.flac": "2"},
		"Cy/Old/CD1/booklet.pdf", "Cy/Old/CD1/Scans/back.jpg", "Cy/Old/CD1/cover.jpg")
	w.moveBack(t, []string{
		"Cy/Big/Disc 01/01 - One.flac", "Cy/Big/Disc 01/cover.jpg", "Cy/Big/Disc 02/01 - One.flac",
		"Cy/Big/Scans/back.jpg", "Cy/Big/booklet.pdf",
	}, nil)
}

// A new disc folder beside one that differs only in case, or where a file of
// that name stays or goes, keeps the album where it is.
func TestMoveFlatDiscsBlocked(t *testing.T) {
	for _, c := range []struct{ name, folder, file, empty, want string }{
		{name: "spelled", folder: "Cy/Old", file: "disc 01/scan.jpg", want: "spelling disc 01"},
		{name: "spelled empty", folder: "Cy/Big", empty: "disc 02", want: "spelling disc 02"},
		{name: "file in the way", folder: "Cy/Old", file: "Disc 01", want: "names Disc 01"},
		{name: "file that stays", folder: "Cy/Big", file: "disc 02", want: "names Disc 02"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := discs(t, map[string]string{c.folder + "/1.flac": "1", c.folder + "/2.flac": "2"})
			if c.file != "" {
				w.put(t, c.folder+"/"+c.file)
			}
			if c.empty != "" {
				if err := os.Mkdir(w.path(c.folder+"/"+c.empty), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			w.scanned(t)

			want := []string{c.folder + " " + c.want}
			if got := w.left(t); !slices.Equal(got, want) {
				t.Errorf("left %q, want %q", got, want)
			}
		})
	}
}

// A hidden track is one of the catalogue: its disc keeps what Kontor knows.
func TestMoveFlatDiscsHidden(t *testing.T) {
	w := discs(t, map[string]string{"Cy/Old/1.flac": "1", "Cy/Old/.2.flac": "2"})
	w.protect(t, "Cy/Old")
	w.moveBack(t, []string{"Cy/Big/Disc 01/01 - One.flac", "Cy/Big/Disc 02/01 - One.flac"},
		[]string{"Cy/Big/Disc 01", "Cy/Big/Disc 02"})
}

// What is left of a parted folder cannot take the name of a folder that is
// still there when it comes.
func TestMoveFlatDiscsOwnName(t *testing.T) {
	w := discs(t, map[string]string{"Cy/Big/CD1/1.flac": "1", "Cy/Big/CD1/2.flac": "2"}, "Cy/Big/CD1/CD1")
	want := []string{"Cy/Big names CD1"}
	if got := w.left(t); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
}

// Where no folder parts, names that only look alike move as they are.
func TestMoveAlikeNames(t *testing.T) {
	for _, c := range []struct {
		name, from, to string
		rules          func(*testing.T) *paths.Rules
		beside         []string // below the album, and there afterwards
		empty          string
	}{
		{name: "file beside a folder", from: "Ann/old", to: "Ann/[2001] Fog", rules: ownRules,
			beside: []string{"info", "Info/a.jpg"}},
		{name: "names only beside a folder", from: "Ann/[2001] Fog", to: "Ann/[2001] Fog", rules: ownRules,
			beside: []string{"info", "Info/a.jpg"}},
		{name: "disc folder spelled twice", from: "Ann/[2001] Fog/CD1", to: "Ann/[2001] Fog/CD1", rules: ownRules,
			beside: []string{"../cd1/back.jpg"}},
		{name: "disc folder renamed by case", from: "Cy/Big/disc 01", to: "Cy/Big/Disc 01", rules: discRules,
			empty: "Scans"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := travelBy(t, c.rules(t))
			artist, album, title := "Ann", "Fog", "01.01 - One.flac"
			if strings.HasPrefix(c.from, "Cy/") {
				artist, album, title = "Cy", "Big", "01 - One.flac"
			}
			w.audio(t, c.from+"/x.flac", tagsOf(artist, album, "2001", "1", "1", "One"))
			want := []string{path.Join(c.to, title)}
			for _, name := range c.beside {
				w.put(t, path.Join(c.from, name))
				want = append(want, path.Join(c.to, name))
			}
			if c.empty != "" {
				if err := os.Mkdir(w.path(c.from+"/"+c.empty), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			w.scanned(t)

			w.moveBack(t, want, nil)
		})
	}
}
