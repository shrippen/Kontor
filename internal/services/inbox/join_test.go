package inbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

const (
	joinRelease = "rel-1"
	joinHome    = "Bo/Sea"
)

// position "1/2" is disc 1, track 2; a part left empty has no tag.
type at struct{ disc, number string }

func wishAt(where at, folder string) plan.Wish {
	tags := model.Tags{}
	if where.disc != "" {
		tags[model.TagDisc] = []string{where.disc}
	}
	if where.number != "" {
		tags[model.TagTrack] = []string{where.number}
	}
	name := where.disc + "." + where.number + ".flac"
	return plan.Wish{
		Track: model.Track{Place: model.Place{Root: model.RootInbox, Rel: "preview/Sea/" + name}},
		Path:  folder + "/" + name, Tags: tags,
	}
}

// joinedWith runs join against an album with a track at each of the places.
func joinedWith(t *testing.T, release string, discs int, held, come []at) (*joined, []plan.Wish, error) {
	t.Helper()
	folders := testkit.Folders(t)
	for i, where := range held {
		tags := wishAt(where, "").Tags
		tags[model.TagReleaseID] = []string{release}
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], joinHome, fmt.Sprintf("%d.flac", i)), tags)
	}
	wishes := make([]plan.Wish, len(come))
	for i, where := range come {
		wishes[i] = wishAt(where, joinHome)
	}
	return (&Service{folders: folders}).join(joinHome, joinRelease, discs, wishes)
}

// A track is there when the album has one of its disc and number; with two
// discs the number alone does not tell.
func TestJoinTwoDiscs(t *testing.T) {
	held := []at{{"1", "1"}, {"1", "2"}, {"2", "2"}}
	come := []at{{"1", "1"}, {"1", "2"}, {"2", "1"}, {"2", "2"}}
	album, wishes, err := joinedWith(t, joinRelease, 2, held, come)
	if err != nil {
		t.Fatal(err)
	}
	if len(wishes) != 1 || wishes[0].Path != joinHome+"/2.1.flac" || len(album.there) != 3 || len(album.audio) != 3 {
		t.Errorf("wishes %+v, there %d, audio %v", wishes, len(album.there), album.audio)
	}
}

func TestJoinRefuses(t *testing.T) {
	come := []at{{"1", "1"}, {"1", "2"}}
	for name, c := range map[string]struct {
		release string
		discs   int
		held    []at
		want    error
	}{
		"another release":          {"rel-2", 1, []at{{"1", "1"}}, ErrOtherRelease},
		"a track without number":   {joinRelease, 1, []at{{"1", ""}}, ErrNumbers},
		"two tracks of one number": {joinRelease, 1, []at{{"1", "1"}, {"", "1"}}, ErrNumbers},
		"no disc of two":           {joinRelease, 2, []at{{"", "1"}}, ErrNumbers},
		"nothing lacks":            {joinRelease, 1, come, ErrNothingLacks},
	} {
		if _, _, err := joinedWith(t, c.release, c.discs, c.held, come); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}

	// One disc: a track without a disc tag is on it.
	if _, wishes, err := joinedWith(t, joinRelease, 1, []at{{"", "1"}}, come); err != nil || len(wishes) != 1 {
		t.Errorf("no disc tag: %d wishes %v", len(wishes), err)
	}
}

// New tracks whose folder by the rules is another are refused.
func TestJoinElsewhere(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], joinHome, "a.flac"),
		model.Tags{model.TagReleaseID: {joinRelease}, model.TagTrack: {"1"}})
	_, _, err := (&Service{folders: folders}).join(joinHome, joinRelease, 1, []plan.Wish{wishAt(at{"1", "2"}, "Bo/Other")})
	if !errors.Is(err, ErrElsewhere) {
		t.Errorf("got %v", err)
	}
}

// Side files take no name the album holds, in any spelling, and no cover
// beside one.
func TestJoinTakes(t *testing.T) {
	album := &joined{names: []string{"Rip.LOG", "cover.png"}, covered: true}
	for rel, want := range map[string]bool{
		"A/rip.log": false, "A/cover.jpg": false, "A/cover.png": false,
		"A/rip.cue": true, "A/01.lrc": true,
	} {
		if got := album.takes(rel); got != want {
			t.Errorf("%s: %v", rel, got)
		}
	}
}
