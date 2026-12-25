package inbox

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// The music neither lists nor searches, plans, moves nor fills the folders
// for audiobooks. A sure album found there before they were ones is
// forgotten, not imported. There is no MusicBrainz here: a search would crash.
func TestBooksAreNoMusic(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	matches := repos.NewMatches(d)
	s := New(folders, nil, nil, change.New(repos.NewChanges(d), repos.NewMark(d), nil, folders), matches, repos.NewAlbums(d),
		Rules{Books: []string{"auto/Audiobooks", "auto/AudioDrama"}, Sure: 95}, jobs.New())
	for _, folder := range []string{"auto/Audiobooks/Fog/CD1", "auto/audiodrama/Sea", "auto/Audiobooks"} {
		testkit.Album(t, folders, folder, ".mp3", 1)
	}
	before := testkit.Tree(t, folders[model.RootInbox])
	for _, folder := range []string{"auto/Audiobooks", "preview/Audiobooks"} {
		if err := matches.Set(model.Found{Folder: folder, Tries: 1, Damaged: []model.Damaged{}, Candidates: []model.Candidate{{ReleaseID: "x", Match: 100}}}); err != nil {
			t.Fatal(err)
		}
	}
	served(t, s)

	if why, err := s.refusal(ask{kind: askMove, folder: "preview/Audiobooks", lane: autoLane}); why != skipTaken || err != nil {
		t.Errorf("move there: %q, %v", why, err)
	}
	if err := s.Pass(context.Background(), time.Now().Add(time.Hour), AlsoImport); err != nil {
		t.Fatal(err)
	}
	if found, err := matches.All(); err != nil || len(found) != 0 {
		t.Errorf("found %v, %v", found, err)
	}
	for _, folder := range []string{"auto/Audiobooks/Fog", "auto/Audiobooks/", "./auto/AUDIOBOOKS/Fog", "auto/x/../AudioDrama", "auto", "."} {
		if _, err := s.Preview(context.Background(), folder, "", model.OriginOwner); !errors.Is(err, errBooks) {
			t.Errorf("preview of %q: %v", folder, err)
		}
		if _, err := s.Search(context.Background(), folder); !errors.Is(err, errBooks) {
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
	rules := Rules{Books: []string{typed}}
	s := New(folders, nil, nil, nil, nil, nil, rules, nil)
	if found, err := s.holding(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("taken for music: %v, %v", found, err)
	}
	for _, folder := range []string{mac, mac + "/Fog", "auto"} {
		if !rules.touchBooks(folder) {
			t.Errorf("%+q holds no books", folder)
		}
	}
}

// The music leaves alone what the audiobooks take as their own.
func TestBooksOfOtherLetters(t *testing.T) {
	for books, folder := range map[string]string{
		"auto/t\u0308x":                       "auto/T\u0308x/Fog",
		"auto/\u03bb\u03bf\u03b3\u03bf\u03c2": "auto/\u039b\u039f\u0393\u039f\u03a3/Fog",
		"auto/\u0130x":                        "auto/ix",
	} {
		if !(Rules{Books: []string{books}}).forBooks(folder) {
			t.Errorf("%+q is music beside %+q", folder, books)
		}
	}
}

// Without libraries every folder of auto is music, and so is one that only
// starts like that of the books.
func TestOtherNamesAreMusic(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "auto/Audiobooks/Fog", ".mp3", 1)
	testkit.Album(t, folders, "auto/Audiobooks 2", ".mp3", 1)
	for want, rules := range map[int]Rules{2: {}, 1: {Books: []string{"auto/Audiobooks"}}} {
		s := New(folders, nil, nil, nil, nil, nil, rules, nil)
		if found, err := s.holding(context.Background()); err != nil || len(found) != want {
			t.Errorf("%v: %v, %v", rules.Books, found, err)
		}
	}
	if (Rules{}).touchBooks("auto") || (Rules{}).forBooks(filepath.Join("auto", "Audiobooks")) {
		t.Error("books without a library")
	}
}
