package prepare

import (
	"maps"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
)

func TestWithSides(t *testing.T) {
	track := func(name, to string) plan.Wish {
		return plan.Wish{Track: model.Track{Place: model.Place{Root: model.RootInbox, Rel: "in/" + name}}, Path: to}
	}
	wishes := []plan.Wish{
		track("01 Café.flac", "A/B/01.01 - Cafe.flac"),
		track("CD2/02 x.flac", "A/B/02.02 - X.flac"),
	}
	names := []string{
		"01 CAFÉ.LRC", "CD2/02 x.elrc", "02 x.lrc", "01 other.lrc", // lyrics: the first two match
		"album.cue", "CD2/album.cue", "rip.log", // the second cue is taken already
		"front.png", "Folder.JPG", "cover.gif", "Scans/cover.jpg", // Folder wins, the others stay
		"notes.txt", "Scans/rip.log", "x.pdf",
		"._album.cue", "CD2/._02 x.lrc", // hidden: stay
	}
	var others []model.File
	for _, name := range names {
		others = append(others, model.File{Name: name})
	}

	come, left := withSides(wishes, others, "in")
	got := map[string]string{}
	for _, side := range come {
		got[side.file.Name] = side.to
	}
	want := map[string]string{
		"01 CAFÉ.LRC":   "A/B/01.01 - Cafe.lrc",
		"CD2/02 x.elrc": "A/B/02.02 - X.elrc",
		"album.cue":     "A/B/album.cue",
		"rip.log":       "A/B/rip.log",
		"Folder.JPG":    "A/B/cover.jpg",
	}
	if !maps.Equal(got, want) {
		t.Errorf("come along: %v", got)
	}

	var stay []string
	for _, file := range left {
		stay = append(stay, file.Name)
	}
	wantStay := []string{"02 x.lrc", "01 other.lrc", "CD2/album.cue", "front.png", "cover.gif", "Scans/cover.jpg", "notes.txt", "Scans/rip.log", "x.pdf", "._album.cue", "CD2/._02 x.lrc"}
	if !slices.Equal(stay, wantStay) {
		t.Errorf("stay behind: %v", stay)
	}
}

// The cover comes by the order cover, folder, front; in the folder before
// a disc folder.
func TestCoverOrder(t *testing.T) {
	wishes := []plan.Wish{{Track: model.Track{Place: model.Place{Rel: "in/CD1/1.flac"}}, Path: "A/B/1.flac"}}
	for want, names := range map[string][]string{
		"front.png":     {"front.png"},
		"Folder.png":    {"front.png", "Folder.png"},
		"CD1/cover.png": {"front.png", "CD1/cover.png", "Folder.png"},
		"cover.webp":    {"CD1/cover.png", "cover.webp"},
	} {
		var others []model.File
		for _, name := range names {
			others = append(others, model.File{Name: name})
		}
		come, _ := withSides(wishes, others, "in")
		if len(come) != 1 || come[0].file.Name != want {
			t.Errorf("%v: %v, want %s", names, come, want)
		}
	}
}

// A track named in NFD finds its lyrics named in NFC.
func TestLyricsUnicodeForm(t *testing.T) {
	nfd, nfc := "01 Cafe\u0301", "01 Caf\u00e9"
	wishes := []plan.Wish{{Track: model.Track{Place: model.Place{Rel: "in/" + nfd + ".flac"}}, Path: "A/B/01.flac"}}

	come, left := withSides(wishes, []model.File{{Name: nfc + ".lrc"}}, "in")
	if len(come) != 1 || come[0].to != "A/B/01.lrc" || len(left) != 0 {
		t.Errorf("come %v, left %v", come, left)
	}
}
