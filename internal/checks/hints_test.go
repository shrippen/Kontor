package checks

import (
	"slices"
	"testing"

	"kontor/internal/model"
)

func TestHints(t *testing.T) {
	good := model.Card{Folder: "Ann/[2001] One", Year: 2001, Tracks: 10, Expected: 10, Codec: "flac",
		Cover: model.CoverFile, ReleaseID: "x", Lyrics: 10}
	with := func(change func(*model.Card)) model.Card {
		c := good
		change(&c)
		return c
	}

	for _, c := range []struct {
		card model.Card
		want string
		kind []model.HintKind
	}{
		{good, "", nil},
		{good, "Ann/[2001] One", nil},
		{good, "ANN/[2001] One", []model.HintKind{model.HintCase}},
		{good, "Ann/[2001] One (Deluxe)", []model.HintKind{model.HintFolder}},
		{with(func(c *model.Card) { c.Folder = "Bjo\u0308rk/[2001] Post" }), "Bj\u00f6rk/[2001] Post", nil},
		{with(func(c *model.Card) { c.Cover = model.CoverNone }), "ANN/[2001] One", []model.HintKind{model.HintCase, model.HintCover}},
		{with(func(c *model.Card) { c.Tracks = 8 }), "", []model.HintKind{model.HintTracks}},
		{with(func(c *model.Card) { c.Problems = 1 }), "", []model.HintKind{model.HintUnreadable}},
		{with(func(c *model.Card) { c.Cover = model.CoverNone }), "", []model.HintKind{model.HintCover}},
		{with(func(c *model.Card) { c.Year = 0 }), "", []model.HintKind{model.HintYear}},
		{with(func(c *model.Card) { c.Year = 1 }), "", []model.HintKind{model.HintYear}},
		{with(func(c *model.Card) { c.Codec = model.CodecMixed }), "", []model.HintKind{model.HintMixed}},
		{with(func(c *model.Card) { c.ReleaseID = "" }), "", []model.HintKind{model.HintNoID}},
		{with(func(c *model.Card) { c.Lyrics = 9 }), "", []model.HintKind{model.HintNoLyrics}},
		{with(func(c *model.Card) { c.Lyrics, c.Instrumental = 9, 1 }), "", nil},
	} {
		var got []model.HintKind
		for _, h := range Hints(c.card, model.Wanted{Path: c.want}) {
			got = append(got, h.Kind)
			if h.Card.Folder != c.card.Folder {
				t.Errorf("hint for %s", h.Card.Folder)
			}
			if folderKind := h.Kind == model.HintCase || h.Kind == model.HintFolder || h.Kind == model.HintRule; folderKind != (h.Want != "") {
				t.Errorf("%s carries want %q", h.Kind, h.Want)
			}
		}
		if !slices.Equal(got, c.kind) {
			t.Errorf("%+v want %q: %v, want %v", c.card, c.want, got, c.kind)
		}
	}
}

func TestHintsNoPath(t *testing.T) {
	c := model.Card{Folder: "Bo/Two", Year: 2001, Cover: model.CoverFile, ReleaseID: "y"} // no tracks: no lyrics missing
	hints := Hints(c, model.Wanted{NoPath: true})
	if len(hints) != 1 || hints[0].Kind != model.HintNoPath || hints[0].Want != "" {
		t.Errorf("hints %+v", hints)
	}
}

// One MusicBrainz release in two folders is the same album twice; each
// copy is named, an album without an ID is none.
func TestTwins(t *testing.T) {
	cards := []model.Card{
		{Folder: "Ann/One", ReleaseID: "a"},
		{Folder: "Ann/One (2)", ReleaseID: "a"},
		{Folder: "Ann/Two", ReleaseID: "b"},
		{Folder: "Bo/X", ReleaseID: ""},
		{Folder: "Bo/Y", ReleaseID: ""},
		{Folder: "Cy/Big/CD1", ReleaseID: "c"},
		{Folder: "Cy/Big/CD2", ReleaseID: "c"},
		{Folder: "Di/Old", ReleaseID: "d"},
		{Folder: "Di/New", ReleaseID: "d"},
	}
	// The halves of one release on disc folders are no copies. A copy
	// tagged anew, with DISCNUMBER, beside an old one without (disc 0)
	// still is one.
	contents := map[string]string{"Ann/One": "1.01 A", "Ann/One (2)": "1.01 A", "Cy/Big/CD1": "1.01 A", "Cy/Big/CD2": "1.01 B",
		"Di/Old": "0.1 A\n0.2 B", "Di/New": "1.1 A\n1.2 B"}
	var got []string
	for _, h := range Twins(cards, contents) {
		if h.Kind != model.HintTwin {
			t.Errorf("%s: kind %s", h.Card.Folder, h.Kind)
		}
		got = append(got, h.Card.Folder)
	}
	if want := []string{"Ann/One", "Ann/One (2)", "Di/Old", "Di/New"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// One release ID on folders with another title at the same place is a
// tag error. Copies, halves on CD1 and CD2, and a copy of single tracks
// are none.
func TestClashes(t *testing.T) {
	cards := []model.Card{
		{Folder: "Ann/One", ReleaseID: "a"},
		{Folder: "Ann/One (2)", ReleaseID: "a"},
		{Folder: "Cy/Big", ReleaseID: "c"},
		{Folder: "Cy/Big (Expanded)", ReleaseID: "c"},
		{Folder: "Cy/Rest", ReleaseID: "c"},
		{Folder: "Di/Half/CD1", ReleaseID: "d"},
		{Folder: "Di/Half/CD2", ReleaseID: "d"},
		{Folder: "Ed/Whole", ReleaseID: "e"},
		{Folder: "Ed/Stray", ReleaseID: "e"},
		{Folder: "Fy/CD1", ReleaseID: "f"},
		{Folder: "Fy/CD2", ReleaseID: "f"},
		{Folder: "Gu/One", ReleaseID: "g"},
		{Folder: "Gu/One (2)", ReleaseID: "g"},
	}
	contents := map[string]string{"Ann/One": "1.1 A", "Ann/One (2)": "1.1 A",
		"Cy/Big": "1.1 A\n1.2 B", "Cy/Big (Expanded)": "1.1 A\n1.2 X", "Cy/Rest": "2.1 C",
		"Di/Half/CD1": "1.1 A", "Di/Half/CD2": "2.1 B",
		"Ed/Whole": "1.1 A\n1.2 B", "Ed/Stray": "1.2 B",
		// Disc 0: the files name no disc, so places cannot be compared.
		"Fy/CD1": "0.1 One", "Fy/CD2": "0.1 Two",
		// Spaces and capitals are no other title.
		"Gu/One": "1.1 Nessun dorma", "Gu/One (2)": "1.1  Nessun Dorma"}
	var got []string
	for _, h := range Clashes(cards, contents) {
		if h.Kind != model.HintClash {
			t.Errorf("%s: kind %s", h.Card.Folder, h.Kind)
		}
		got = append(got, h.Card.Folder)
	}
	if want := []string{"Cy/Big", "Cy/Big (Expanded)"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A soundtrack beside its artist is listed apart, with the rule it
// escaped; a difference only in capitals stays a matter of spelling.
func TestHintsRule(t *testing.T) {
	c := model.Card{Folder: "Ann/[2001] One", Year: 2001, Cover: model.CoverFile, ReleaseID: "y"}
	rule := "albumtypes: soundtrack"
	hints := Hints(c, model.Wanted{Path: "Soundtracks/[2001] One", Rule: rule})
	if len(hints) != 1 || hints[0].Kind != model.HintRule || hints[0].Rule != rule || hints[0].Want != "Soundtracks/[2001] One" {
		t.Errorf("hints %+v", hints)
	}
	if hints := Hints(c, model.Wanted{Path: "ANN/[2001] One", Rule: rule}); len(hints) != 1 || hints[0].Kind != model.HintCase {
		t.Errorf("capitals: %+v", hints)
	}
}

// Capitals are a matter of spelling also where only the small letter has a sign
// of its own.
func TestHintsCaseOneSign(t *testing.T) {
	c := model.Card{Folder: "\u1e97/One", Year: 2001, Cover: model.CoverFile, ReleaseID: "y"}
	if hints := Hints(c, model.Wanted{Path: "T\u0308/One"}); len(hints) != 1 || hints[0].Kind != model.HintCase {
		t.Errorf("%+v", hints)
	}
}
