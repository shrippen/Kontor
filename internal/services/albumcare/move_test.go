package albumcare_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// ownRules are those of kontor.example.yaml.
func ownRules(t *testing.T) *paths.Rules {
	t.Helper()
	data, err := os.ReadFile("../../../kontor.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var set settings.Settings
	if err := yaml.Unmarshal(data, &set); err != nil {
		t.Fatal(err)
	}
	rules, err := paths.New(set.Paths)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// trip is a world whose albums can be moved. step, if set, is told of every
// step of a change before it is done; before may fail it, or die, ahead of it.
type trip struct {
	world
	rules  *paths.Rules
	step   func(n int)
	before func(n int) error
	done   int
}

// counting tells of each step.
type counting struct {
	*apply.Writer
	trip *trip
}

func (c counting) Do(step model.Step) error {
	n := c.trip.done
	c.trip.done++
	if c.trip.before != nil {
		if err := c.trip.before(n); err != nil {
			return err
		}
	}
	if err := c.Writer.Do(step); err != nil {
		return err
	}
	if c.trip.step != nil {
		c.trip.step(n)
	}
	return nil
}

func travel(t *testing.T) *trip {
	t.Helper()
	return travelBy(t, ownRules(t))
}

// travelBy is travel with other rules than those of the example.
func travelBy(t *testing.T, rules *paths.Rules) *trip {
	t.Helper()
	w := newWorld(t)
	out := &trip{world: w, rules: rules}
	out.world.library = suiteOf(w.albums, repos.NewMark(w.db), w.folders, rules)
	changes := change.New(repos.NewChanges(w.db), repos.NewMark(w.db), apply.New(w.folders, apply.Writable), w.folders)
	if err := (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	out.start(t)
	return out
}

// start wires the services anew on the same database and folders, as a start
// of the program does.
func (w *trip) start(t *testing.T) {
	t.Helper()
	log := repos.NewChanges(w.db)
	w.library = suiteOf(w.albums, repos.NewMark(w.db), w.folders, w.rules)
	w.changes = change.New(log, repos.NewMark(w.db), counting{apply.New(w.folders, apply.Writable), w}, w.folders)
	// An album that cannot be finished is told, as the program logs it.
	if err := w.changes.Repair(); err != nil {
		t.Log(err)
	}

	w.library.UseChanges(w.changes, served(t))
	w.library.UseRuns(log, served(t))
}

// served is a queue that runs until the test ends.
func served(t *testing.T) *jobs.Queue {
	t.Helper()
	queue := jobs.New()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done) // also when a test ends the job as a crash would
		queue.Serve(ctx)
	}()
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	t.Cleanup(func() { stop(); <-done })
	return queue
}

// tagsOf are the tags of one track.
func tagsOf(artist, album, date, disc, track, title string, more ...string) model.Tags {
	out := model.Tags{"ALBUMARTIST": {artist}, "ARTIST": {artist}, "ALBUM": {album}, "DATE": {date}, "DISCNUMBER": {disc}, "TRACKNUMBER": {track}, "TITLE": {title}}
	for i := 0; i < len(more); i += 2 {
		out[more[i]] = []string{more[i+1]}
	}
	return out
}

func (w *trip) put(t *testing.T, rel string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(w.path(rel)), 0o755), os.WriteFile(w.path(rel), []byte("text of "+rel), 0o644)); err != nil {
		t.Fatal(err)
	}
}

// collection is a library with every kind of the folder rules, none of it
// where they want it.
func collection(t *testing.T) *trip {
	t.Helper()
	w := travel(t)

	// An album, under a folder of the artist in another spelling, with all
	// that may lie beside its tracks; and a second one of hers.
	w.audio(t, "ann/fog/a.flac", tagsOf("Ann", "Fog", "2001", "1", "1", "One"))
	w.audio(t, "ann/fog/b.flac", tagsOf("Ann", "Fog", "2001", "1", "2", "Two"))
	for _, name := range []string{"a.lrc", "a.ttml", "a.elrc", "b.txt", "cover.jpg", "disc.png", "fog.cue", "fog.log", "notes.pdf", ".DS_Store", "Scans/back.jpg", "Scans/.hidden/x"} {
		w.put(t, "ann/fog/"+name)
	}
	w.audio(t, "ann/rain/1.mp3", tagsOf("Ann", "Rain", "2002", "1", "1", "Wet"))
	w.put(t, "ann/artist.jpg")

	// A sampler, a soundtrack kept with its artist, two discs in folders.
	w.audio(t, "Mix/1.flac", tagsOf("Various Artists", "Mix", "1999", "1", "1", "Hit", "ARTIST", "Cy", "COMPILATION", "1"))
	w.audio(t, "Bob/Seed/1.flac", tagsOf("Bob", "Seed", "2003", "1", "1", "Score", "RELEASETYPE", "soundtrack"))
	w.put(t, "Bob/artist.jpg")
	w.audio(t, "Cy/Big/CD1/1.flac", tagsOf("Cy", "Big", "2004", "1", "1", "Left"))
	w.audio(t, "Cy/Big/CD2/1.flac", tagsOf("Cy", "Big", "2004", "2", "1", "Right"))
	w.put(t, "Cy/Big/CD1/1.lrc")
	w.put(t, "Cy/Big/big.cue")

	// Two of one name, told apart by the label; characters a path cannot have.
	w.audio(t, "x/dot/1.flac", tagsOf("Di", "Dot", "2005", "1", "1", "A", "LABEL", "Red"))
	w.audio(t, "y/dot/1.flac", tagsOf("Di", "Dot", "2005", "1", "1", "A", "LABEL", "Blue"))
	w.audio(t, "AC DC/T.N.T/1.flac", tagsOf("AC/DC", "T.N.T.", "1975", "1", "1", "Who?"))

	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.remember(t)
	return w
}

// remember gives albums what only Kontor knows of them.
func (w *trip) remember(t *testing.T) {
	t.Helper()
	exec := func(query string, args ...any) {
		if _, err := w.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{"ann/fog", "Cy/Big/CD2"} {
		exec("INSERT INTO album_notes (folder, added, source) VALUES (?, 7, 'MusicBrainz')", folder)
		exec("INSERT INTO kept_fields (folder, tag) VALUES (?, 'GENRE')", folder)
		exec("INSERT INTO picked (folder) VALUES (?)", folder)
		exec("INSERT INTO revised_hidden (folder, changes) VALUES (?, '[]')", folder)
		exec("INSERT INTO revised (folder, asked, due, changes) VALUES (?, 1, 2, '[]')", folder)
		exec("INSERT INTO compared (folder, release, asked) VALUES (?, '{}', 3)", folder)
	}
	exec("INSERT INTO track_notes (folder, name, instrumental) VALUES ('ann/fog', 'b.flac', 1)")
	exec("INSERT INTO lyric_finds (folder, name, source, text, sure, album, length, failed, asked_artist, asked_title, asked_album, asked_length) VALUES ('ann/fog', 'a.flac', 'lrclib', 'la', 1, '', 0, '', '', '', '', 0)")
	exec("INSERT INTO prints (folder, name, size, changed, length_ms, items) VALUES ('ann/fog', 'a.flac', 1, 2, 3, x'00')")
	exec("INSERT INTO doubles (grp, key, folder, name) VALUES (1, 'k', 'ann/fog', 'a.flac')")
	for _, owner := range []string{"album:ann/fog", "artist:1"} {
		exec(`INSERT INTO picture_offers (owner, sum, medium, source, note, address, disc, width, height, size, place, added, thumb)
			VALUES (?, 's', 0, 'folder', '', '', 0, 1, 1, 1, 'library:ann/fog/cover.jpg', 1, x'00')`, owner)
		exec("INSERT INTO picture_looks (owner, looked, missed, left_out) VALUES (?, 1, '', 0)", owner)
	}
	exec("INSERT INTO checked (folder, name, size, changed, damage) VALUES ('ann/fog', 'a.flac', 1, 2, '')")
}

// state is the library and what the database holds of its albums, one line
// each.
func (w *trip) state(t *testing.T) []string {
	t.Helper()
	var out []string
	for name, content := range testkit.Tree(t, w.folders[model.RootLibrary]) {
		out = append(out, "file "+strings.TrimPrefix(name, w.folders[model.RootLibrary])+" "+content)
	}
	for _, query := range []string{
		"SELECT * FROM albums", "SELECT folder, name, size, changed FROM files",
		"SELECT folder, name, disc, track, title, lyrics FROM tracks", "SELECT folder, color FROM covers",
		"SELECT * FROM album_notes", "SELECT * FROM track_notes", "SELECT * FROM kept_fields", "SELECT * FROM picked",
		"SELECT * FROM revised", "SELECT * FROM revised_hidden", "SELECT * FROM compared", "SELECT * FROM checked",
		"SELECT * FROM lyric_finds", "SELECT folder, name FROM prints", "SELECT * FROM doubles",
		"SELECT owner, place FROM picture_offers", "SELECT owner FROM picture_looks",
	} {
		out = append(out, w.rows(t, query)...)
	}
	slices.Sort(out)
	return out
}

func (w *trip) rows(t *testing.T, query string) []string {
	t.Helper()
	rows, err := w.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		values := make([]any, len(columns))
		for i := range values {
			values[i] = new(any)
		}
		if err := rows.Scan(values...); err != nil {
			t.Fatal(err)
		}
		line := query
		for _, v := range values {
			line += fmt.Sprint(" ", *v.(*any))
		}
		out = append(out, line)
	}
	return out
}

func differ(t *testing.T, got, want []string) {
	t.Helper()
	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Error("new:", line)
		}
	}
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Error("gone:", line)
		}
	}
}

// stage waits for the run to be that far.
func (w *trip) stage(t *testing.T, want albumcare.Stage) albumcare.Many {
	t.Helper()
	for deadline := time.Now().Add(editWait); ; time.Sleep(time.Millisecond) {
		now := w.library.Many()
		if now.Stage == want {
			return now
		}
		if time.Now().After(deadline) {
			t.Fatalf("stage %q, want %q: %+v", now.Stage, want, now)
		}
	}
}

func (w *trip) preview(t *testing.T) albumcare.Many {
	t.Helper()
	if err := w.library.AskMoveAll(); err != nil {
		t.Fatal(err)
	}
	return w.stage(t, albumcare.StagePlanned)
}

func (w *trip) move(t *testing.T) albumcare.Many {
	t.Helper()
	if err := w.library.AskRun(w.preview(t).ID); err != nil {
		t.Fatal(err)
	}
	return w.stage(t, albumcare.StageDone)
}

func (w *trip) back(t *testing.T, run int64) {
	t.Helper()
	if err := w.library.AskBack(run); err != nil {
		t.Fatal(err)
	}
	if done := w.stage(t, albumcare.StageDone); len(done.Skipped) > 0 {
		t.Fatalf("not taken back: %+v", done.Skipped)
	}
}

// moved are the files of the collection where the rules want them.
var moved = []string{
	"Ann/[2001] Fog/01.01 - One.flac", "Ann/[2001] Fog/01.01 - One.lrc", "Ann/[2001] Fog/01.01 - One.ttml", "Ann/[2001] Fog/01.01 - One.elrc",
	"Ann/[2001] Fog/01.02 - Two.flac", "Ann/[2001] Fog/01.02 - Two.txt", "Ann/[2001] Fog/cover.jpg", "Ann/[2001] Fog/disc.png",
	"Ann/[2001] Fog/fog.cue", "Ann/[2001] Fog/fog.log", "Ann/[2001] Fog/notes.pdf", "Ann/[2001] Fog/.DS_Store",
	"Ann/[2001] Fog/Scans/back.jpg", "Ann/[2001] Fog/Scans/.hidden/x",
	"Ann/[2002] Rain/01.01 - Wet.mp3", "Ann/artist.jpg",
	"Various Artists/[1999] Mix/01.01 Cy - Hit.flac",
	"Soundtracks/[2003] Seed/01.01  Bob - Score.flac", "Bob/artist.jpg",
	"Cy/[2004] Big/CD1/01.01 - Left.flac", "Cy/[2004] Big/CD1/01.01 - Left.lrc", "Cy/[2004] Big/CD2/02.01 - Right.flac", "Cy/[2004] Big/big.cue",
	"Di/[2005] Dot [Red]/01.01 - A.flac", "Di/[2005] Dot [Blue]/01.01 - A.flac",
	"AC_DC/[1975] T.N.T_/01.01 - Who_.flac",
}

func (w *trip) files(t *testing.T) []string {
	t.Helper()
	var out []string
	for name, content := range testkit.Tree(t, w.folders[model.RootLibrary]) {
		if content != "folder" {
			out = append(out, strings.TrimPrefix(name, w.folders[model.RootLibrary]+"/"))
		}
	}
	slices.Sort(out)
	return out
}

// followed checks that what Kontor knows of the collection is under the new
// names, and that a scan reads nothing anew.
func (w *trip) followed(t *testing.T) {
	t.Helper()
	for query, rows := range map[string][]string{
		"SELECT folder FROM album_notes ORDER BY folder": {"Ann/[2001] Fog", "Cy/[2004] Big/CD2"},
		"SELECT folder FROM kept_fields ORDER BY folder": {"Ann/[2001] Fog", "Cy/[2004] Big/CD2"},
		"SELECT folder FROM revised ORDER BY folder":     {"Ann/[2001] Fog", "Cy/[2004] Big/CD2"},
		"SELECT folder || '/' || name FROM track_notes":  {"Ann/[2001] Fog/01.02 - Two.flac"},
		"SELECT folder || '/' || name FROM checked":      {"Ann/[2001] Fog/01.01 - One.flac"},
		"SELECT folder || '/' || name FROM lyric_finds":  {"Ann/[2001] Fog/01.01 - One.flac"},
		"SELECT folder || '/' || name FROM prints":       {"Ann/[2001] Fog/01.01 - One.flac"},
		"SELECT folder || '/' || name FROM doubles":      {"Ann/[2001] Fog/01.01 - One.flac"},
		"SELECT owner FROM picture_looks ORDER BY owner": {"album:Ann/[2001] Fog", "artist:1"},
		"SELECT owner || ' ' || place FROM picture_offers ORDER BY owner": {
			"album:Ann/[2001] Fog library:Ann/[2001] Fog/cover.jpg", "artist:1 library:Ann/[2001] Fog/cover.jpg"},
	} {
		got := w.rows(t, query)
		for i := range got {
			got[i] = strings.TrimPrefix(got[i], query+" ")
		}
		if !slices.Equal(got, rows) {
			t.Errorf("%s: %q", query, got)
		}
	}
	result, err := w.library.Scan(context.Background())
	if err != nil || result.Read != 0 || result.Gone != 0 {
		t.Errorf("scan after the move: %+v %v", result, err)
	}

	// The history of an album goes with it.
	of, err := repos.NewChanges(w.db).OfFolder("Cy/[2004] Big/CD1")
	if err != nil || len(of) != 1 {
		t.Errorf("history %v %v", of, err)
	}
}

// Every kind of the folder rules moves with all that lies with it, what
// Kontor knows of an album goes along, and taking the run back leaves files and
// catalogue as they were (KONZEPT, phase 4).
func TestMoveAndBack(t *testing.T) {
	w := collection(t)
	before := w.state(t)
	told := map[string]bool{}
	w.changes.OnApplied(func(folders []string) {
		for _, f := range folders {
			told[f] = true
		}
	})

	preview := w.preview(t)
	if len(preview.Skipped) > 0 || len(preview.Moves) != 8 {
		t.Fatalf("preview %+v %+v", preview.Moves, preview.Skipped)
	}
	if !maps.Equal(testkit.Tree(t, w.folders[model.RootLibrary]), testkit.Tree(t, w.folders[model.RootLibrary])) {
		t.Fatal("the preview wrote")
	}
	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	done := w.stage(t, albumcare.StageDone)
	if done.Done != 8 || len(done.Skipped) > 0 {
		t.Fatalf("done %d, skipped %+v %v", done.Done, done.Skipped, done.Err)
	}
	want := slices.Sorted(slices.Values(moved))
	if got := w.files(t); !slices.Equal(got, want) {
		t.Fatalf("files\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, old := range []string{"ann", "Mix", "x", "y", "Cy/Big", "AC DC", "Bob/Seed"} {
		if _, err := os.Stat(w.path(old)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", old, err)
		}
	}

	// Navidrome is told of the old and the new folders (A-07).
	for _, folder := range []string{"ann/fog", "Ann/[2001] Fog", "Cy/Big", "Cy/[2004] Big", "ann", "Ann"} {
		if !told[folder] {
			t.Errorf("not told of %s", folder)
		}
	}

	w.followed(t)

	w.back(t, done.Run)
	differ(t, w.state(t), before)
}

// A stop between two albums leaves the rest to go on with, also after a start
// anew; the whole run is one to take back.
func TestMoveStoppedAndOn(t *testing.T) {
	for _, at := range []int{0, 5, 16} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			w := collection(t)
			before := w.state(t)
			w.step = func(n int) {
				if n == at {
					w.library.StopRun()
				}
			}
			stopped := w.move(t)
			left, err := w.library.Unfinished()
			if err != nil || left.Waiting == 0 || left.Done != stopped.Done || len(left.Skipped) > 0 {
				t.Fatalf("left %+v %v", left, err)
			}

			w.step = nil
			w.start(t)
			if err := w.library.AskContinue(); err != nil {
				t.Fatal(err)
			}
			done := w.stage(t, albumcare.StageDone)
			if done.Done != left.Waiting || len(done.Skipped) > 0 || done.Run != stopped.Run {
				t.Fatalf("done %+v", done)
			}
			if got := w.files(t); len(got) != len(moved) || !slices.Contains(got, "Ann/artist.jpg") {
				t.Errorf("files %q", got)
			}
			w.back(t, done.Run)
			differ(t, w.state(t), before)
		})
	}
}

// A crash at any step: the start finishes the album, the rest of the move
// waits, and all of it can be taken back (O-6).
func TestMoveCrash(t *testing.T) {
	for _, at := range []int{0, 7, 15, 17, 24} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			w := collection(t)
			before := w.state(t)
			died := make(chan struct{})
			w.step = func(n int) {
				if n == at {
					close(died)
					runtime.Goexit()
				}
			}
			if err := w.library.AskRun(w.preview(t).ID); err != nil {
				t.Fatal(err)
			}
			select {
			case <-died:
			case <-time.After(editWait):
				t.Fatal("no such step")
			}

			w.step = nil
			w.start(t)
			left, err := w.library.Unfinished()
			if last := at == 24; err != nil || (left.Waiting == 0) != last {
				t.Fatalf("left %+v %v", left, err)
			}
			if left.Waiting > 0 {
				w.goOn(t)
			}
			if got := w.files(t); !slices.Equal(got, slices.Sorted(slices.Values(moved))) {
				t.Errorf("files %q", got)
			}
			runs := w.rows(t, "SELECT max(run) FROM changes")
			if !strings.HasSuffix(runs[0], " 1") {
				t.Fatal("run", runs)
			}
			w.back(t, 1)
			differ(t, w.state(t), before)
		})
	}
}

// goOn has what is left of a move done.
func (w *trip) goOn(t *testing.T) {
	t.Helper()
	if err := w.library.AskContinue(); err != nil {
		t.Fatal(err)
	}
	if done := w.stage(t, albumcare.StageDone); len(done.Skipped) > 0 {
		t.Fatalf("skipped %+v", done.Skipped)
	}
}

// A crash in an album that cannot be finished takes it back; going on names
// why it stays.
func TestMoveCrashUndone(t *testing.T) {
	w := collection(t)
	died := make(chan struct{})
	w.step = func(n int) {
		if n == 2 { // the first file of Cy/Big
			close(died)
			runtime.Goexit()
		}
	}
	if err := w.library.AskRun(w.preview(t).ID); err != nil {
		t.Fatal(err)
	}
	<-died
	if err := os.Remove(w.path("Cy/Big/big.cue")); err != nil {
		t.Fatal(err)
	}

	w.step = nil
	w.start(t)
	for _, name := range []string{"CD1/1.flac", "CD2/1.flac", "CD1/1.lrc"} {
		if _, err := os.Stat(w.path("Cy/Big/" + name)); err != nil {
			t.Error("not taken back:", err)
		}
	}
	if err := w.library.AskContinue(); err != nil {
		t.Fatal(err)
	}
	done := w.stage(t, albumcare.StageDone)
	if len(done.Skipped) != 1 || done.Skipped[0].Folder != "Cy/Big" || done.Skipped[0].Why != "changed" {
		t.Errorf("skipped %+v", done.Skipped)
	}
}

// Taking back a move that stopped drops what was left of it.
func TestMoveBackDropsRest(t *testing.T) {
	w := collection(t)
	before := w.state(t)
	w.step = func(n int) {
		if n == 2 {
			w.library.StopRun()
		}
	}
	stopped := w.move(t)
	w.back(t, stopped.Run)
	if left, err := w.library.Unfinished(); err != nil || left.Waiting != 0 {
		t.Errorf("left %+v %v", left, err)
	}
	differ(t, w.state(t), before)
}

// What changed since the preview stays, and is named.
func TestMoveChangedSince(t *testing.T) {
	w := collection(t)
	preview := w.preview(t)
	w.put(t, "ann/fog/new.txt")
	w.put(t, "Di/[2005] Dot [Red]/in the way")
	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	done := w.stage(t, albumcare.StageDone)
	got := map[string]albumcare.SkipWhy{}
	for _, skip := range done.Skipped {
		got[skip.Folder] = skip.Why
	}
	want := map[string]albumcare.SkipWhy{"ann/fog": "changed", "x/dot": "taken"}
	if !maps.Equal(got, want) || done.Done != 6 {
		t.Errorf("done %d, skipped %v", done.Done, got)
	}
	// Her album that moved is not the last of hers: the picture stays.
	if _, err := os.Stat(w.path("ann/artist.jpg")); err != nil {
		t.Error(err)
	}
}

// What cannot move is left out of the preview, with why.
func TestMoveLeftOut(t *testing.T) {
	w := travel(t)
	album := func(folder, artist, title string, more ...string) {
		w.audio(t, folder+"/1.flac", tagsOf(artist, title, "2001", "1", "1", "One", more...))
	}
	album("a/1", "Same", "Twin") // two albums nothing tells apart
	album("a/2", "Same", "Twin")
	album("b", "Taken", "Here")
	w.put(t, "Taken/[2001] Here/x.pdf")
	album("Eve/Old", "Eve", "New") // a folder in another spelling stays
	album("eve/[2001] Stays", "eve", "Stays")
	album("c", "Names", "Alike") // lyrics that would share a name
	w.put(t, "c/1.lrc")
	w.put(t, "c/01.01 - One.LRC")
	album("d", "Root", "Nest")
	album("d/inner", "Root", "Inner")
	w.audio(t, "e/1.flac", model.Tags{"ALBUM": {"Untagged"}})
	album("i", "Blocked", "Way") // a file where its folder would go
	w.put(t, "Blocked")
	album("j", "Tagged", "Since") // written to after the scan
	album("f", "Stale", "Files")
	album("g", "Linked", "Files")
	album("h", "Long", "Deep")
	// A file so deep that a longer folder name is one too long.
	deep := "h"
	for len(w.path(deep))+201 < 4080 {
		deep += "/" + strings.Repeat("y", 200)
	}
	w.put(t, deep+"/"+strings.Repeat("z", 4089-len(w.path(deep))-1))
	w.audio(t, "Fine/[2001] Right/01.01 - One.flac", tagsOf("Fine", "Right", "2001", "1", "1", "One"))

	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.put(t, "f/booklet.pdf")
	if err := os.Remove(w.path("f/booklet.pdf")); err != nil {
		t.Fatal(err)
	}
	w.audio(t, "f/2.flac", tagsOf("Stale", "Files", "2001", "1", "2", "Two"))
	w.audio(t, "j/1.flac", tagsOf("Tagged", "Since", "2001", "1", "1", "Another"))
	if err := os.Symlink(w.path("g/1.flac"), w.path("g/link")); err != nil {
		t.Fatal(err)
	}

	if err := w.library.AskMoveAll(); err != nil {
		t.Fatal(err)
	}
	preview := w.stage(t, albumcare.StagePlanned)
	got := map[string]albumcare.SkipWhy{}
	for _, skip := range preview.Skipped {
		got[skip.Folder] = skip.Why
	}
	want := map[string]albumcare.SkipWhy{"a/1": "shared", "a/2": "shared", "b": "taken", "Eve/Old": "spelling", "c": "names",
		"d": "nested", "e": "tags", "f": "stale", "g": "files", "h": "long", "i": "taken", "j": "stale"}
	for folder, why := range want {
		if got[folder] != why {
			t.Errorf("%s: %q, want %q", folder, got[folder], why)
		}
	}
	// The one inside another moves out of it; that one can go afterwards.
	var moves []string
	for _, move := range preview.Moves {
		moves = append(moves, move.Folder)
	}
	if !slices.Contains(moves, "d/inner") || slices.Contains(moves, "Fine/[2001] Right") {
		t.Errorf("moves %q", moves)
	}
}

// Only names change where the folder is right.
func TestMoveNamesOnly(t *testing.T) {
	w := travel(t)
	w.audio(t, "Ann/[2001] Fog/x.flac", tagsOf("Ann", "Fog", "2001", "1", "1", "One"))
	w.put(t, "Ann/[2001] Fog/x.lrc")
	w.put(t, "Ann/[2001] Fog/cover.jpg")
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := w.state(t)

	done := w.move(t)
	want := []string{"Ann/[2001] Fog/01.01 - One.flac", "Ann/[2001] Fog/01.01 - One.lrc", "Ann/[2001] Fog/cover.jpg"}
	if got := w.files(t); done.Done != 1 || !slices.Equal(got, want) {
		t.Fatalf("%+v: %q", done.Skipped, got)
	}
	w.back(t, done.Run)
	differ(t, w.state(t), before)
}

// An album that lies where the general rule wants it, but not where a special
// one does, moves only when chosen by name.
func TestMoveSpecialRule(t *testing.T) {
	w := travel(t)
	w.audio(t, "Bob/[2003] Seed/01.01  Bob - Score.flac", tagsOf("Bob", "Seed", "2003", "1", "1", "Score", "RELEASETYPE", "soundtrack"))
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if preview := w.preview(t); len(preview.Moves) != 0 || len(preview.Skipped) != 0 {
		t.Errorf("all by the rules: %+v %+v", preview.Moves, preview.Skipped)
	}
	if err := w.library.AskMove([]string{"Bob/[2003] Seed"}); err != nil {
		t.Fatal(err)
	}
	if preview := w.stage(t, albumcare.StagePlanned); len(preview.Moves) != 1 || preview.Moves[0].To != "Soundtracks/[2003] Seed" {
		t.Errorf("chosen: %+v %+v", preview.Moves, preview.Skipped)
	}
}

// The history of an album follows it over several moves (S-03).
func TestMoveHistory(t *testing.T) {
	w := travel(t)
	w.audio(t, "a/1.flac", tagsOf("Ann", "Fog", "2001", "1", "1", "One"))
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.move(t)
	w.audio(t, "Ann/[2001] Fog/01.01 - One.flac", tagsOf("Ann", "Fog", "2002", "1", "1", "One"))
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.move(t)

	of, err := repos.NewChanges(w.db).OfFolder("Ann/[2002] Fog")
	if err != nil || len(of) != 2 {
		t.Errorf("history %v %v", of, err)
	}
}

// The picture of an artist stays while music of his does, and the preview says
// which of the two it is.
func TestMovePicture(t *testing.T) {
	w := travel(t)
	w.audio(t, "Ann/a/1.flac", tagsOf("Zed", "Fog", "2001", "1", "1", "One"))
	w.audio(t, "Ann/b/1.flac", tagsOf("Zed", "Rain", "2001", "1", "1", "One"))
	w.put(t, "Ann/artist.jpg")
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		chosen []string
		want   string
	}{{[]string{"Ann/a"}, "0 1"}, {[]string{"Ann/a", "Ann/b"}, "1 0"}} {
		if err := w.library.AskMove(c.chosen); err != nil {
			t.Fatal(err)
		}
		var picture, stays int
		for _, move := range w.stage(t, albumcare.StagePlanned).Moves {
			picture, stays = picture+len(move.Picture), stays+len(move.Stays)
		}
		if got := fmt.Sprint(picture, " ", stays); got != c.want {
			t.Errorf("%q: picture and stays %s, want %s", c.chosen, got, c.want)
		}
	}
}

// A run that stops early counts albums too: here one of two discs is left out
// and the other not tried.
func TestManyStoppedDiscs(t *testing.T) {
	w := travel(t)
	stop := func(int64) error {
		w.library.StopRun()
		time.Sleep(100 * time.Millisecond) // the stop reaches the run by itself
		return library.ErrStale
	}
	never := func(int64) error { return errors.New("tried after the stop") }
	if err := w.library.AskTasks(albumcare.ForTags, []albumcare.Task{{Folder: "Ann/Fog/CD1", Do: stop}, {Folder: "Ann/Fog/CD2", Do: never}}); err != nil {
		t.Fatal(err)
	}
	done := w.stage(t, albumcare.StageDone)
	if !done.Stopped || done.Done != 0 || done.Total != 1 || len(done.Skipped) != 1 {
		t.Errorf("%d of %d, skipped %+v", done.Done, done.Total, done.Skipped)
	}
}
