package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

const newFolder = "preview/new album"

// spectrum answers every measure alike.
type spectrum struct {
	found model.Cutoff
	err   error
}

func (s spectrum) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	return s.found, s.err
}

var (
	wholeSound = spectrum{found: model.Cutoff{Hz: 21800, Drop: 80, Rest: -80}}
	cutSound   = spectrum{found: model.Cutoff{Hz: 16000, Drop: 80, Rest: -80}}
)

// incoming are the titles the import of newFolder would write.
func incoming(t *testing.T, a *app) (titles []string) {
	t.Helper()
	got, err := a.inbox.Preview(context.Background(), newFolder, testRelease, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range got.Change.Steps {
		if step.Kind == model.StepCopy && len(step.After) > 0 {
			titles = append(titles, wrkit.Get(step.After, model.TagTitle))
		}
	}
	if len(titles) != 2 || slices.Contains(titles, "") {
		t.Fatalf("titles %q", titles)
	}
	return titles
}

// albumOf puts an album of the release with these titles into the library.
func albumOf(t *testing.T, a *app, folders files.Folders, ext string, titles []string) {
	t.Helper()
	for i, title := range titles {
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], oldHome, string(rune('a'+i))+ext),
			model.Tags{"ALBUM": {"Old"}, "TITLE": {title}})
	}
	found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: oldHome})
	if err != nil {
		t.Fatal(err)
	}
	entry := checks.Entry(found)
	entry.Album.ReleaseID = testRelease
	if err := repos.NewAlbums(a.db).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
}

// betterWorld has a searched folder of two FLAC files in preview.
func betterWorld(t *testing.T) (*app, files.Folders, []string) {
	t.Helper()
	a, folders, matches := autoApp(t, newFolder)
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{newFolder: 80})
	return a, folders, incoming(t, a)
}

// A replacement says why it is not proven better and whole (Z-12).
func TestReplaceDoubts(t *testing.T) {
	lost := model.Doubt{Kind: model.DoubtLost, Name: "Only here"}
	for name, c := range map[string]struct {
		old    string // format of the album there
		titles func([]string) []string
		sound  *spectrum
		broken bool
		want   []model.DoubtKind
	}{
		"better and whole": {old: ".mp3", sound: &wholeSound},
		"a title less":     {old: ".mp3", sound: &wholeSound, titles: func(n []string) []string { return append(n, lost.Name) }, want: []model.DoubtKind{model.DoubtLost}},
		"another album": {old: ".mp3", sound: &wholeSound, titles: func([]string) []string { return []string{"Else", "Other"} },
			want: []model.DoubtKind{model.DoubtLost, model.DoubtLost, model.DoubtSame}},
		"just as good": {old: ".flac", sound: &wholeSound, want: []model.DoubtKind{model.DoubtSame}},
		"fake FLAC":    {old: ".mp3", sound: &cutSound, want: []model.DoubtKind{model.DoubtFake, model.DoubtFake}},
		"not measured": {old: ".mp3", want: []model.DoubtKind{model.DoubtUnmeasured}},
		"damaged":      {old: ".mp3", sound: &wholeSound, broken: true, want: []model.DoubtKind{model.DoubtDamaged}},
	} {
		t.Run(name, func(t *testing.T) {
			a, folders, titles := betterWorld(t)
			if c.titles != nil {
				titles = c.titles(titles)
			}
			albumOf(t, a, folders, c.old, titles)
			if c.sound != nil {
				a.prep.UseSpectrum(*c.sound)
			}
			if c.broken {
				cutShort(t, filepath.Join(folders[model.RootInbox], newFolder, "track 1.flac"))
			}

			got, err := a.inbox.PreviewReplace(context.Background(), newFolder, testRelease)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := a.changes.Get(got.Change.ID)
			if err != nil {
				t.Fatal(err)
			}
			var kinds []model.DoubtKind
			for _, d := range stored.Doubts {
				kinds = append(kinds, d.Kind)
			}
			if !slices.Equal(kinds, c.want) {
				t.Errorf("doubts %+v, want %v", stored.Doubts, c.want)
			}
			watching(t, a)
			if r := resultOf(t, a, newFolder); !slices.Equal(r.Doubts, stored.Doubts) || r.Loses() != (slices.Contains(c.want, model.DoubtLost) || slices.Contains(c.want, model.DoubtDamaged)) {
				t.Errorf("the page has %+v", r.Doubts)
			}
		})
	}
}

// A lossy album replaced by a better one comes back byte for byte.
func TestReplaceBetterUndo(t *testing.T) {
	a, folders, titles := betterWorld(t)
	albumOf(t, a, folders, ".mp3", titles)
	a.prep.UseSpectrum(wholeSound)
	library := testkit.Tree(t, folders[model.RootLibrary])

	got, err := a.inbox.PreviewReplace(context.Background(), newFolder, testRelease)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(got.Change.ID); err != nil {
		t.Fatal(err)
	}
	if maps.Equal(testkit.Tree(t, folders[model.RootLibrary]), library) {
		t.Fatal("nothing was replaced")
	}
	if _, err := a.changes.Undo(got.Change.ID); err != nil {
		t.Fatal(err)
	}
	if now := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(now, library) {
		t.Errorf("the library differs after undo: %v", now)
	}
}

// A preview stopped while it measures stores nothing.
func TestReplaceDoubtsStopped(t *testing.T) {
	a, folders, titles := betterWorld(t)
	albumOf(t, a, folders, ".mp3", titles)
	ctx, cancel := context.WithCancel(context.Background())
	a.prep.UseSpectrum(stops(cancel))
	before, err := a.changes.List(10)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := a.inbox.Preview(ctx, newFolder, testRelease, model.OriginOwner); err != nil {
		t.Fatal(err) // no replacement: nothing is measured
	}
	_, err = a.prep.PreviewPaired(ctx, newFolder, testRelease, model.OriginOwner, prepare.PreviewReplace, oldHome, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("preview: %v, want canceled", err)
	}
	if after, err := a.changes.List(10); err != nil || len(after) != len(before)+1 {
		t.Errorf("%d changes %v, want %d", len(after), err, len(before)+1)
	}
}

// stops cancels the run at the first measure.
type stops context.CancelFunc

func (s stops) Cutoff(ctx context.Context, _ string, _ int, _ time.Duration) (model.Cutoff, error) {
	s()
	return model.Cutoff{}, ctx.Err()
}

// cutShort leaves a file without the end of its sound.
func cutShort(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data[:len(data)-200], 0o644); err != nil {
		t.Fatal(err)
	}
}

// An old album with a file that cannot be read, or is cut short, still gets
// its preview; what it lacks by that counts for the new one (Z-12).
func TestReplaceSpoiled(t *testing.T) {
	for name, c := range map[string]struct {
		old   string
		spoil func(t *testing.T, dir string, titles []string)
		want  []model.DoubtKind
	}{
		"empty, named as a new title": {".mp3", func(t *testing.T, dir string, titles []string) {
			drop(t, filepath.Join(dir, "b.mp3"))
			empty(t, filepath.Join(dir, "02 "+titles[1]+".mp3"))
		}, nil},
		"empty, of no new title": {".mp3", func(t *testing.T, dir string, _ []string) {
			empty(t, filepath.Join(dir, "09 Only here.mp3"))
		}, []model.DoubtKind{model.DoubtUnread}},
		"cut short": {".flac", func(t *testing.T, dir string, _ []string) {
			cutShort(t, filepath.Join(dir, "a.flac"))
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			a, folders, titles := betterWorld(t)
			albumOf(t, a, folders, c.old, titles)
			c.spoil(t, filepath.Join(folders[model.RootLibrary], oldHome), titles)
			a.prep.UseSpectrum(wholeSound)

			if got := kindsOf(t, a); !slices.Equal(got, c.want) {
				t.Errorf("doubts %v, want %v", got, c.want)
			}
		})
	}
}

// A suspicion the owner hid does not make the new album better.
func TestReplaceHiddenSuspicion(t *testing.T) {
	a, folders, titles := betterWorld(t)
	albumOf(t, a, folders, ".flac", titles)
	a.prep.UseSpectrum(wholeSound)
	for _, query := range []string{
		`INSERT INTO cutoffs (folder, name, size, changed, hz, drop_db, rest_db)
			SELECT folder, name, size, changed, 16000, 80, -80 FROM files WHERE folder = ?`,
	} {
		if _, err := a.db.Exec(query, oldHome); err != nil {
			t.Fatal(err)
		}
	}
	if err := repos.NewAlbums(a.db).HideFake(oldHome); err != nil {
		t.Fatal(err)
	}

	if got, want := kindsOf(t, a), []model.DoubtKind{model.DoubtSame}; !slices.Equal(got, want) {
		t.Errorf("doubts %v, want %v", got, want)
	}
}

// The new files are measured a few at once, as they are for loudness.
func TestReplaceMeasuresAtOnce(t *testing.T) {
	a, folders, titles := betterWorld(t)
	albumOf(t, a, folders, ".mp3", titles)
	a.prep.UseSpectrum(&meeting{both: make(chan struct{})})

	if got := kindsOf(t, a); len(got) != 0 {
		t.Errorf("doubts %v: the files were measured one after the other", got)
	}
}

// meeting measures only once a second measure runs beside the first.
type meeting struct {
	running atomic.Int32
	both    chan struct{}
}

func (m *meeting) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	if m.running.Add(1) == 2 {
		close(m.both)
	}
	select {
	case <-m.both:
		return wholeSound.found, nil
	case <-time.After(5 * time.Second):
		return model.Cutoff{}, errors.New("alone")
	}
}

// kindsOf previews the replacement and names its doubts.
func kindsOf(t *testing.T, a *app) (kinds []model.DoubtKind) {
	t.Helper()
	got, err := a.inbox.PreviewReplace(context.Background(), newFolder, testRelease)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := a.changes.Get(got.Change.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range stored.Doubts {
		kinds = append(kinds, d.Kind)
	}
	return kinds
}

func drop(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func empty(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A file with too little sound to tell casts no doubt beside measured ones.
func TestReplaceQuietPiece(t *testing.T) {
	a, folders, titles := betterWorld(t)
	albumOf(t, a, folders, ".mp3", titles)
	a.prep.UseSpectrum(&hush{})

	if got := kindsOf(t, a); len(got) != 0 {
		t.Errorf("doubts %v", got)
	}
}

// hush hears nothing in the first file it is asked about.
type hush struct{ asked atomic.Int32 }

func (h *hush) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	if h.asked.Add(1) == 1 {
		return model.Cutoff{}, nil
	}
	return wholeSound.found, nil
}
