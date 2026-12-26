package prepare

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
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

// title is the one of the track the release has there; no tag is disc 1.
func (a at) title() string {
	return "Song " + cmp.Or(a.disc, "1") + "." + a.number
}

func wishAt(where at, folder string) plan.Wish {
	tags := model.Tags{model.TagTitle: {where.title()}}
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
// The release has the tracks that come.
func joinedWith(t *testing.T, release string, held, come []at) (*joined, []plan.Wish, error) {
	t.Helper()
	folders := testkit.Folders(t)
	for i, where := range held {
		tags := wishAt(where, "").Tags
		tags[model.TagReleaseID] = []string{release}
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], joinHome, fmt.Sprintf("%d.flac", i)), tags)
	}
	return joinHeld(t, folders, come)
}

// joinHeld is joinedWith for an album that is in the library already.
func joinHeld(t *testing.T, folders files.Folders, come []at) (*joined, []plan.Wish, error) {
	t.Helper()
	wishes, tracks := make([]plan.Wish, len(come)), make([]model.ReleaseTrack, len(come))
	for i, where := range come {
		wishes[i] = wishAt(where, joinHome)
		tracks[i].Tags = wishes[i].Tags
	}
	return (&Planner{folders: folders}).join(joinHome, joinRelease, tracks, wishes)
}

// A track is there when the album has one of its disc and number; with two
// discs the number alone does not tell.
func TestJoinTwoDiscs(t *testing.T) {
	held := []at{{"1", "1"}, {"1", "2"}, {"2", "2"}}
	come := []at{{"1", "1"}, {"1", "2"}, {"2", "1"}, {"2", "2"}}
	album, wishes, err := joinedWith(t, joinRelease, held, come)
	if err != nil {
		t.Fatal(err)
	}
	if len(wishes) != 1 || wishes[0].Path != joinHome+"/2.1.flac" || len(album.there) != 3 || len(album.audio) != 3 {
		t.Errorf("wishes %+v, there %d, audio %v", wishes, len(album.there), album.audio)
	}
}

func TestJoinRefuses(t *testing.T) {
	come := []at{{"1", "1"}, {"1", "2"}}
	two := append(come, at{"2", "1"}, at{"2", "2"})
	for name, c := range map[string]struct {
		release string
		held    []at
		come    []at
		want    error
	}{
		"another release":          {"rel-2", []at{{"1", "1"}}, come, ErrOtherRelease},
		"a track without number":   {joinRelease, []at{{"1", ""}}, come, ErrNumbers},
		"two tracks of one number": {joinRelease, []at{{"1", "1"}, {"", "1"}}, come, ErrNumbers},
		"no disc of two":           {joinRelease, []at{{"", "1"}}, two, ErrNumbers},
		"nothing lacks":            {joinRelease, come, come, ErrNothingLacks},
		// Disc 2 goes on counting: 2.3 and 2.4 are 2.1 and 2.2.
		"counted over the discs": {joinRelease, []at{{"1", "1"}, {"1", "2"}, {"2", "3"}, {"2", "4"}}, two, ErrUnlike},
	} {
		if _, _, err := joinedWith(t, c.release, c.held, c.come); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}

	// One disc: a track without a disc tag is on it.
	if _, wishes, err := joinedWith(t, joinRelease, []at{{"", "1"}}, come); err != nil || len(wishes) != 1 {
		t.Errorf("no disc tag: %d wishes %v", len(wishes), err)
	}
}

// An album that lacks a track in the middle and was numbered anew: its 2 is
// the 3 of the release. By the numbers alone it would get that one twice.
func TestJoinNumberedAnew(t *testing.T) {
	folders := testkit.Folders(t)
	for number, title := range map[string]string{"1": "Song 1.1", "2": "Song 1.3"} {
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], joinHome, number+".flac"), model.Tags{
			model.TagReleaseID: {joinRelease}, model.TagTrack: {number}, model.TagTitle: {title},
		})
	}
	_, wishes, err := joinHeld(t, folders, []at{{"1", "1"}, {"1", "2"}, {"1", "3"}})
	if !errors.Is(err, ErrUnlike) {
		t.Errorf("%d wishes, %v", len(wishes), err)
	}
}

// Only a readable picture in the album's own folder is its cover, by any
// name of a cover.
func TestJoinCovered(t *testing.T) {
	for name, c := range map[string]struct {
		file    string
		content []byte
		want    bool
	}{
		"cover":              {"cover.png", picture(t), true},
		"folder":             {"folder.png", picture(t), true},
		"another picture":    {"back.png", picture(t), false},
		"in a folder within": {"Scans/cover.png", picture(t), false},
		"broken":             {"cover.png", []byte("no picture"), false},
	} {
		folders := testkit.Folders(t)
		dir := filepath.Join(folders[model.RootLibrary], joinHome)
		tags := wishAt(at{"1", "1"}, "").Tags
		tags[model.TagReleaseID] = []string{joinRelease}
		testkit.Audio(t, filepath.Join(dir, "1.flac"), tags)
		file := filepath.Join(dir, c.file)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, c.content, 0o644)); err != nil {
			t.Fatal(err)
		}

		album, _, err := joinHeld(t, folders, []at{{"1", "1"}, {"1", "2"}})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if album.covered != c.want {
			t.Errorf("%s: covered %v", name, album.covered)
		}
	}
}

func picture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// New tracks whose folder by the rules is another are refused.
func TestJoinElsewhere(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], joinHome, "a.flac"),
		model.Tags{model.TagReleaseID: {joinRelease}, model.TagTrack: {"1"}, model.TagTitle: {"Song 1.1"}})
	release := []model.ReleaseTrack{{Tags: wishAt(at{"1", "1"}, "").Tags}, {Tags: wishAt(at{"1", "2"}, "").Tags}}
	_, _, err := (&Planner{folders: folders}).join(joinHome, joinRelease, release, []plan.Wish{wishAt(at{"1", "2"}, "Bo/Other")})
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
