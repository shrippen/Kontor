package inbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// mixedWorld holds auto/Mix, adopted: twelve tracks that are one release by
// their titles, the last tagged with another album (#206).
func mixedWorld(t *testing.T) *waitWorld {
	t.Helper()
	w := newWait(t)
	var tracks []string
	for i := 1; i <= 12; i++ {
		n, title, album := fmt.Sprint(i), fmt.Sprintf("Song %02d", i), "Fog"
		if i == 12 {
			album = "Sea"
		}
		tracks = append(tracks, `{"id":"t`+n+`","position":`+n+`,"number":"`+n+`","title":"`+title+`","recording":{"id":"r`+n+`","title":"`+title+`"},`+byAnn+`}`)
		testkit.Audio(t, w.inInbox(fmt.Sprintf("auto/Mix/%02d.flac", i)), model.Tags{"ALBUM": {album}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {n}})
	}
	w.answers = map[string]string{
		"/release":          `{"releases":[{"id":"` + foggy + `","score":100,"title":"Fog","date":"2001","track-count":12,` + byAnn + `}]}`,
		"/release/" + foggy: `{"id":"` + foggy + `","title":"Fog","date":"2001",` + byAnn + `,"media":[{"position":1,"track-count":12,"tracks":[` + strings.Join(tracks, ",") + `]}]}`,
	}
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	return w
}

// stays checks that two passes import nothing of the mixed folder and know it
// is mixed.
func (w *waitWorld) stays(t *testing.T) {
	t.Helper()
	w.pass(t, quietNow())
	w.pass(t, quietNow())
	if row := w.row(t, "auto/Mix"); w.audioIn(t) != 0 || !mixed(row) {
		t.Errorf("%d imported, problem %q, albums %v", w.audioIn(t), row.Problem, row.Albums)
	}
}

// After a search that could not read the folder its albums are not known, and
// a search asked for reads them and the damage anew.
func TestMixedAfterReadError(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := mixedWorld(t)
		hidden := w.inInbox("auto/Mix/.sync")
		must(t, os.Mkdir(hidden, 0o755))
		testkit.Close(t, hidden)
		w.pass(t, quietNow())
		if row := w.row(t, "auto/Mix"); !row.Problem.Any() || row.Albums != nil {
			t.Errorf("problem %q, albums %v", row.Problem, row.Albums)
		}

		must(t, os.Chmod(hidden, 0o755))
		must(t, w.searchLocked(context.Background(), w.row(t, "auto/Mix")))
		if row := w.row(t, "auto/Mix"); row.Problem.Any() || !mixed(row) || row.Damaged == nil {
			t.Errorf("asked: problem %q, albums %v, damaged %v", row.Problem, row.Albums, row.Damaged)
		}
		w.stays(t)
	})
}

// A row stored with no albums, as after such a search before, is read anew.
func TestMixedStoredAsNone(t *testing.T) {
	w := mixedWorld(t)
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	row := w.row(t, "auto/Mix")
	row.Albums, row.Sound = []model.Group{}, model.Sound{} // that search told no sound either
	must(t, w.matches.Set(row))
	w.stays(t)
}

// A search asked for after a problem keeps what the sound told before, while
// it cannot be asked about (E-16).
func TestSearchAfterProblemKeepsHeard(t *testing.T) {
	w, _ := newEars(t)
	w.files(t, "prepare/Bare", 1, nil)
	w.pass(t, quietNow())
	w.deafen()
	row := w.row(t, "prepare/Bare")
	row.Problem = model.FolderProblem{Kind: model.ProblemPreview, Text: "no space left"}
	must(t, w.matches.Set(row))

	must(t, w.searchLocked(context.Background(), w.row(t, "prepare/Bare")))
	if row := w.row(t, "prepare/Bare"); len(row.Candidates) != 1 || row.Problem.Any() {
		t.Errorf("problem %q, %d releases", row.Problem, len(row.Candidates))
	}
}

// bareWorld holds preview/Bare, searched once: two tracks without an album tag
// that the sound told, so the row has no problem and names no album.
func bareWorld(t *testing.T) *waitWorld {
	t.Helper()
	w, _ := newEars(t)
	w.files(t, "preview/Bare", 2, nil)
	w.pass(t, quietNow())
	if row := w.row(t, "preview/Bare"); row.Problem.Any() || len(row.Albums) != 0 {
		t.Fatalf("problem %q, albums %v", row.Problem, row.Albums)
	}
	return w
}

// opened counts how often the files of a folder were opened while run ran.
func opened(t *testing.T, dir string, run func()) int {
	t.Helper()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK)
	must(t, err)
	defer syscall.Close(fd)
	_, err = syscall.InotifyAddWatch(fd, dir, syscall.IN_OPEN)
	must(t, err)

	run()

	n, buf := 0, make([]byte, 1<<16)
	for {
		size, err := syscall.Read(fd, buf)
		if err != nil {
			return n // nothing left
		}
		for at := 0; at < size; {
			mask, length := binary.NativeEndian.Uint32(buf[at+4:]), binary.NativeEndian.Uint32(buf[at+12:])
			if mask&syscall.IN_ISDIR == 0 && length > 0 {
				n++
			}
			at += syscall.SizeofInotifyEvent + int(length)
		}
	}
}

func (w *waitWorld) passes(t *testing.T, n int) {
	t.Helper()
	for range n {
		w.pass(t, quietNow())
	}
}

// A folder that was read and names no album is not read again. A row from
// before, with neither albums nor sound, is read once.
func TestNoAlbumReadOnce(t *testing.T) {
	w := bareWorld(t)
	dir := w.inInbox("preview/Bare")
	w.passes(t, 1)
	if n := opened(t, dir, func() { w.passes(t, 3) }); n != 0 {
		t.Errorf("searched: %d files opened", n)
	}

	row := w.row(t, "preview/Bare")
	row.Albums, row.Sound = []model.Group{}, model.Sound{}
	must(t, w.matches.Set(row))
	if n := opened(t, dir, func() { w.passes(t, 1) }); n == 0 {
		t.Error("an old row was not read")
	}
	if n := opened(t, dir, func() { w.passes(t, 3) }); n != 0 {
		t.Errorf("old row: %d files opened", n)
	}
}

// A folder that cannot be read any more is warned of once at most, also with
// an old row.
func TestNoAlbumUnread(t *testing.T) {
	for name, old := range map[string]bool{"searched": false, "old row": true} {
		t.Run(name, func(t *testing.T) {
			testkit.AsUser(t, func(t *testing.T) {
				w := bareWorld(t)
				if old {
					row := w.row(t, "preview/Bare")
					row.Albums, row.Sound = []model.Group{}, model.Sound{}
					must(t, w.matches.Set(row))
				}
				hidden := w.inInbox("preview/Bare/.sync")
				must(t, os.Mkdir(hidden, 0o755))
				testkit.Close(t, hidden)

				var log bytes.Buffer
				before := slog.Default()
				slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
				t.Cleanup(func() { slog.SetDefault(before) })
				w.passes(t, 3)
				if n := strings.Count(log.String(), "tell the albums"); n > 1 {
					t.Errorf("%d warnings", n)
				}
			})
		})
	}
}

// oldRow makes the row of a folder one as after a failed read before: no
// albums and no sound.
func (w *waitWorld) oldRow(t *testing.T, folder string) model.Found {
	t.Helper()
	row := w.row(t, folder)
	row.Albums, row.Sound = []model.Group{}, model.Sound{}
	must(t, w.matches.Set(row))
	return w.row(t, folder)
}

// Albums and sound of an old row are stored as one: if that fails, nothing
// says the folder was read.
func TestMixedSaveFails(t *testing.T) {
	w := mixedWorld(t)
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	w.oldRow(t, "auto/Mix")
	_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE OF albums ON matches BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	must(t, err)
	if err := w.Pass(context.Background(), quietNow(), AlsoImport); err == nil {
		t.Fatal("saved")
	}
	_, err = w.db.Exec("DROP TRIGGER full")
	must(t, err)
	w.stays(t)
}

// A read that fails says only the problem, and only of the row the pass had.
func TestMixedReadErrorLate(t *testing.T) {
	broken := func(t *testing.T) (*waitWorld, model.Found) {
		t.Helper()
		w := mixedWorld(t)
		must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
		had := w.oldRow(t, "auto/Mix")
		must(t, os.WriteFile(w.inInbox("auto/Mix/13.flac"), []byte("not audio"), 0o644))
		return w, had
	}

	t.Run("searched meanwhile", func(t *testing.T) {
		w, had := broken(t)
		now := had
		now.Searched, now.Candidates = had.Searched.Add(time.Second), []model.Candidate{{ReleaseID: "new"}}
		must(t, w.matches.Set(now))
		must(t, w.keepAlbums(had))
		if row := w.row(t, "auto/Mix"); row.Problem.Any() || len(row.Candidates) != 1 || row.Candidates[0].ReleaseID != "new" {
			t.Errorf("problem %q, releases %v", row.Problem, row.Candidates)
		}
	})
	t.Run("trashed meanwhile", func(t *testing.T) {
		w, had := broken(t)
		must(t, os.RemoveAll(w.inInbox("auto/Mix")))
		must(t, w.matches.Drop([]string{"auto/Mix"}))
		must(t, w.keepAlbums(had))
		rows, err := w.matches.All()
		must(t, err)
		if row, ok := rows["auto/Mix"]; ok {
			t.Errorf("listed again: %q", row.Problem)
		}
	})
}
