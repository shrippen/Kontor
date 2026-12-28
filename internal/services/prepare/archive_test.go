package prepare

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"path/filepath"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

var errUnusable = errors.New("unusable")

// shelfArchive answers for the archive and counts how often it is asked.
type shelfArchive struct {
	data   []byte
	err    error
	asked  int
	groups []string
}

func (a *shelfArchive) Front(_ context.Context, _, group string) ([]byte, error) {
	a.asked++
	a.groups = append(a.groups, group)
	return a.data, a.err
}

const coverAt = "A/B/cover.jpg"

var bare = []plan.Wish{{Path: "A/B/1.flac"}}

// An album without a cover gets that of the release chosen; nothing else asks.
func TestArchived(t *testing.T) {
	pictured := []plan.Wish{{Path: "A/B/1.flac", Track: model.Track{Pictures: 1}}}
	chosen := terms{folder: "preview/x", releaseID: firstID, tidy: true}
	var huge bytes.Buffer
	if err := jpeg.Encode(&huge, image.NewGray(image.Rect(0, 0, 9000, 8000)), nil); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		data   []byte
		err    error
		wishes []plan.Wish
		come   []sideFile
		by     terms
		album  *joined
		want   model.ArchiveAnswer
		asked  int
	}{
		"found":                   {data: testkit.Cover(t), want: model.ArchiveFound, asked: 1},
		"nothing there":           {want: model.ArchiveNone, asked: 1},
		"down":                    {err: errors.New("gone"), want: model.ArchiveFailed, asked: 1},
		"no picture":              {data: []byte("<html>"), want: model.ArchiveFailed, asked: 1},
		"too big":                 {data: huge.Bytes(), want: model.ArchiveFailed, asked: 1},
		"a file of the folder":    {come: []sideFile{{to: coverAt}}},
		"no release":              {by: terms{folder: "preview/x", tidy: true}},
		"bootleg":                 {by: terms{folder: "bootleg/x", releaseID: firstID}},
		"joined with a cover":     {album: &joined{covered: true}},
		"joined without one":      {album: &joined{}, data: testkit.Cover(t), want: model.ArchiveFound, asked: 1},
		"a broken file named so":  {album: &joined{names: []string{"cover.jpg"}}, data: testkit.Cover(t), want: model.ArchiveBlocked, asked: 1},
		"pictures stay, not tidy": {wishes: pictured, by: terms{folder: "preview/x", releaseID: firstID}},
		"not tidy, without any":   {by: terms{folder: "preview/x", releaseID: firstID}, want: model.ArchiveNone, asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			if c.wishes == nil {
				c.wishes = bare
			}
			if c.by.releaseID == "" && c.by.folder == "" {
				c.by = chosen
			}
			archive := &shelfArchive{data: c.data, err: c.err}
			p := &Planner{}
			p.UseArchive(archive, errUnusable)
			written, got, err := p.archived(context.Background(), c.wishes, c.come, c.by, c.album)
			if err != nil || got != c.want || archive.asked != c.asked {
				t.Fatalf("answer %q, asked %d, err %v; want %q, %d", got, archive.asked, err, c.want, c.asked)
			}
			if (len(written) == 1) != (c.want == model.ArchiveFound) || len(written) == 1 && (written[0].Path != coverAt || written[0].Content != string(c.data)) {
				t.Errorf("written: %d files", len(written))
			}
			if c.asked > 0 && archive.groups[0] != "" {
				t.Errorf("asked for the group %q", archive.groups[0])
			}
		})
	}
}

// The picture taken out of the tracks goes before the archive's.
func TestEmbeddedFirst(t *testing.T) {
	folders := testkit.Folders(t)
	place := model.Place{Root: model.RootInbox, Rel: "preview/x/1.flac"}
	file := filepath.Join(folders[model.RootInbox], place.Rel)
	testkit.Audio(t, file, nil)
	testkit.Pictures(t, file, 1)
	archive := &shelfArchive{data: testkit.Cover(t)}
	p := &Planner{folders: files.Folders(folders)}
	p.UseArchive(archive, errUnusable)

	wishes := []plan.Wish{{Path: "A/B/1.flac", Track: model.Track{Place: place, Pictures: 1}}}
	made, err := p.newFiles(context.Background(), wishes, nil, terms{folder: "preview/x", releaseID: firstID, tidy: true}, nil)
	if err != nil || archive.asked != 0 || made.cover != "" || len(made.written) != 1 || made.written[0].Path != "A/B/cover.png" {
		t.Fatalf("asked %d, %q, %d written, %v", archive.asked, made.cover, len(made.written), err)
	}
}

// "Nothing there" is remembered, a failure and a picture are not; the owner who
// asks anew gets the archive asked.
func TestArchiveRemembered(t *testing.T) {
	p := &Planner{}
	p.Remember(repos.NewAnswers(testkit.Database(t)), time.Hour, time.Hour)
	ask := func(archive *shelfArchive, fresh Freshness, want model.ArchiveAnswer, asked int) {
		t.Helper()
		p.UseArchive(archive, errUnusable)
		_, got, err := p.archived(context.Background(), bare, nil, terms{folder: "auto/x", releaseID: firstID, fresh: fresh}, nil)
		if err != nil || got != want || archive.asked != asked {
			t.Fatalf("%q, asked %d, %v; want %q, %d", got, archive.asked, err, want, asked)
		}
	}

	down := &shelfArchive{err: errors.New("gone")}
	ask(down, AskAnew, model.ArchiveFailed, 1)
	ask(down, AskAnew, model.ArchiveFailed, 2)

	has := &shelfArchive{data: testkit.Cover(t)}
	ask(has, AskAnew, model.ArchiveFound, 1)
	ask(has, AskKept, model.ArchiveFound, 2)

	none := &shelfArchive{}
	ask(none, AskKept, model.ArchiveNone, 1)
	ask(none, AskKept, model.ArchiveNone, 1)
	ask(none, AskAnew, model.ArchiveNone, 2)
}

// An album that is joined has a cover in a track of its own too; a broken one
// there is none.
func TestJoinedPictured(t *testing.T) {
	for name, c := range map[string]struct {
		picture []byte
		asked   int
	}{
		"usable": {testkit.Cover(t), 0},
		"broken": {[]byte("\x89PNG\r\n\x1a\nno more"), 1},
	} {
		t.Run(name, func(t *testing.T) {
			folders := testkit.Folders(t)
			tags := wishAt(at{"", "1"}, "").Tags
			tags[model.TagReleaseID] = []string{joinRelease}
			held := filepath.Join(folders[model.RootLibrary], joinHome, "1.flac")
			testkit.Audio(t, held, tags)
			if err := taglib.WriteImage(held, c.picture); err != nil {
				t.Fatal(err)
			}
			album, wishes, err := joinHeld(t, folders, []at{{"", "1"}, {"", "2"}})
			if err != nil {
				t.Fatal(err)
			}

			archive := &shelfArchive{}
			p := &Planner{}
			p.UseArchive(archive, errUnusable)
			_, answer, err := p.archived(context.Background(), wishes, nil, terms{folder: "preview/x", releaseID: firstID, tidy: true}, album)
			if err != nil || archive.asked != c.asked || (answer == "") != (c.asked == 0) {
				t.Errorf("asked %d, %q, %v", archive.asked, answer, err)
			}
		})
	}
}

// After a failure the archive is left alone for a while, but not by the owner
// who asks; an unusable picture and a cancel are no failure.
func TestArchiveRests(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	now := start
	archive := &shelfArchive{}
	p := &Planner{}
	p.UseArchive(archive, errUnusable)
	p.now = func() time.Time { return now }
	ask := func(after time.Duration, fresh Freshness, err error, want model.ArchiveAnswer, asked int) {
		t.Helper()
		now, archive.err = start.Add(after), err
		_, got, failed := p.archived(context.Background(), bare, nil, terms{folder: "auto/x", releaseID: firstID, fresh: fresh}, nil)
		if failed != nil || got != want || archive.asked != asked {
			t.Fatalf("after %s: %q, asked %d, %v; want %q, %d", after, got, archive.asked, failed, want, asked)
		}
	}

	ask(0, AskKept, fmt.Errorf("big: %w", errUnusable), model.ArchiveFailed, 1)
	ask(0, AskKept, errors.New("gone"), model.ArchiveFailed, 2)
	ask(time.Minute, AskKept, nil, model.ArchiveFailed, 2)
	ask(time.Minute, AskAnew, errors.New("gone"), model.ArchiveFailed, 3)
	ask(archivePause, AskKept, nil, model.ArchiveFailed, 3) // from the last failure
	ask(archivePause+time.Minute, AskKept, nil, model.ArchiveNone, 4)
	ask(archivePause+time.Minute, AskKept, errors.New("gone"), model.ArchiveFailed, 5)
	ask(archivePause+2*time.Minute, AskAnew, nil, model.ArchiveNone, 6)
	ask(archivePause+2*time.Minute, AskKept, nil, model.ArchiveNone, 7)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	archive.err = context.Canceled
	if _, _, err := p.archived(cancelled, bare, nil, terms{folder: "auto/x", releaseID: firstID}, nil); err == nil {
		t.Fatal("cancel not told")
	}
	ask(archivePause+2*time.Minute, AskKept, nil, model.ArchiveNone, 9)
}
