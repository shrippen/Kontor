package inbox

import (
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// refusedAsBooks says whether a folder was refused as one for audiobooks.
func refusedAsBooks(err error) bool {
	return err != nil && strings.Contains(err.Error(), "this folder of the inbox is for audiobooks")
}

// readChanges is a change.Service that writes no file.
func readChanges(t *testing.T, folders files.Folders) *change.Service {
	d := testkit.Database(t)
	return change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.ReadOnly), folders)
}

// The music neither lists nor searches, plans, moves nor fills the folders
// for audiobooks. A sure album found there before they were ones is
// forgotten, not imported. There is no MusicBrainz here: a search would crash.
func TestBooksAreNoMusic(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	matches := repos.NewMatches(d)
	s := newService(folders, nil, nil, change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.ReadOnly), folders), matches, repos.NewAlbums(d),
		prepare.Rules{Books: []string{"auto/Audiobooks", "auto/AudioDrama"}, Sure: 95}, jobs.New())
	for _, folder := range []string{"auto/Audiobooks/Fog/CD1", "auto/audiodrama/Sea", "auto/Audiobooks"} {
		testkit.Album(t, folders, folder, ".mp3", 1)
	}
	before := testkit.Tree(t, folders[model.RootInbox])
	for _, folder := range []string{"auto/Audiobooks", "preview/Audiobooks"} {
		if err := matches.Set(model.Found{Folder: folder, Tries: 1, Damaged: []model.Damaged{}, Misnamed: []model.Misnamed{}, Candidates: []model.Candidate{{ReleaseID: "x", Match: 100}}}); err != nil {
			t.Fatal(err)
		}
	}
	served(t, s)

	if why, err := s.refusal(ask{kind: askMove, folder: "preview/Audiobooks", wish: wish{Lane: autoLane}}); why != skipTaken || err != nil {
		t.Errorf("move there: %q, %v", why, err)
	}
	if err := s.Pass(context.Background(), time.Now().Add(time.Hour), AlsoImport); err != nil {
		t.Fatal(err)
	}
	if found, err := matches.All(); err != nil || len(found) != 0 {
		t.Errorf("found %v, %v", found, err)
	}
	for _, folder := range []string{"auto/Audiobooks/Fog", "auto/Audiobooks/", "./auto/AUDIOBOOKS/Fog", "auto/x/../AudioDrama", "auto", "."} {
		if _, err := s.Preview(context.Background(), folder, "", model.OriginOwner); !refusedAsBooks(err) {
			t.Errorf("preview of %q: %v", folder, err)
		}
		if _, err := s.Search(context.Background(), folder); !refusedAsBooks(err) {
			t.Errorf("search of %q: %v", folder, err)
		}
	}
	next := func() (Upload, error) { return Upload{Path: "1.mp3", Data: strings.NewReader("x")}, nil }
	if _, err := s.Take(autoLane, "audiobooks", next); !errors.Is(err, ErrBadName) {
		t.Errorf("upload: %v", err)
	}
	if after := testkit.Tree(t, folders[model.RootInbox]); !maps.Equal(after, before) {
		t.Errorf("the inbox changed: %v", after)
	}
}

// A folder for audiobooks is one also as macOS writes its name, each umlaut as
// two signs.
func TestUmlautBooksAreNoMusic(t *testing.T) {
	const typed, mac = "auto/H\u00f6rb\u00fccher", "auto/Ho\u0308rbu\u0308cher"
	folders := testkit.Folders(t)
	testkit.Album(t, folders, mac+"/Fog", ".mp3", 1)
	rules := prepare.Rules{Books: []string{typed}}
	s := newService(folders, nil, nil, readChanges(t, folders), nil, nil, rules, nil)
	if found, err := s.holding(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("taken for music: %v, %v", found, err)
	}
}

// Without libraries every folder of auto is music, and so is one that only
// starts like that of the books.
func TestOtherNamesAreMusic(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "auto/Audiobooks/Fog", ".mp3", 1)
	testkit.Album(t, folders, "auto/Audiobooks 2", ".mp3", 1)
	for want, rules := range map[int]prepare.Rules{2: {}, 1: {Books: []string{"auto/Audiobooks"}}} {
		s := newService(folders, nil, nil, readChanges(t, folders), nil, nil, rules, nil)
		if found, err := s.holding(context.Background()); err != nil || len(found) != want {
			t.Errorf("%v: %v, %v", rules.Books, found, err)
		}
	}
}

// An upload may go to a folder for audiobooks, and only to one of them.
func TestTakeBook(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	rules := prepare.Rules{Books: []string{"preview/Audiobooks"}, Sure: 95}
	changes := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	s := newService(folders, nil, nil, changes, repos.NewMatches(d), repos.NewAlbums(d), rules, jobs.New())
	served(t, s)
	file := func() func() (Upload, error) {
		sent := false
		return func() (Upload, error) {
			if sent {
				return Upload{}, io.EOF
			}
			sent = true
			return Upload{Path: "1.mp3", Data: strings.NewReader("x")}, nil
		}
	}

	if folder, err := s.Take("preview/Audiobooks", "Fog", file()); err != nil || folder != "preview/Audiobooks/Fog" {
		t.Fatalf("%q %v", folder, err)
	}
	for _, lane := range []string{"preview/Other", "preview/Audiobooks/Fog", "library"} {
		if _, err := s.Take(lane, "Sea", file()); !errors.Is(err, ErrNoLane) {
			t.Errorf("%s: %v", lane, err)
		}
	}
}
