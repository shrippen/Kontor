package books

import (
	"os"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// layed is a library beside which Fog by Ann Lee lies in the inbox.
type layed struct {
	lay  func(t *testing.T, w intake)
	held model.BookHeld // of Fog; "": it is taken in
}

func (c layed) check(t *testing.T) {
	t.Helper()
	w, _ := newAuto(t)
	c.lay(t, w)
	w.scanned(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)

	got := strings.Contains(w.onShelf(t), "Ann Lee/Fog/Fog.m4b")
	if c.held == "" {
		if !got {
			t.Errorf("not taken in: %+v", w.arrival(t, fogFolder).Auto)
		}
		return
	}
	if got {
		t.Fatalf("a second copy: %s", w.onShelf(t))
	}
	if held := w.arrival(t, fogFolder).Held(); held != c.held {
		t.Errorf("held %q", held)
	}
}

// tagged lays an audio file into the library.
func tagged(name string, tags model.Tags) func(t *testing.T, w intake) {
	return func(t *testing.T, w intake) { testkit.Audio(t, w.library()+"/"+name, tags) }
}

// noSound lays a file nobody can hear into the library.
func noSound(name string) func(t *testing.T, w intake) {
	return func(t *testing.T, w intake) { write(t, w.library()+"/"+name, "no sound") }
}

// What the catalogue does not surely know may be the same book.
func TestAutoUnclearShelf(t *testing.T) {
	for name, c := range map[string]layed{
		"damaged, the title in the folder": {func(t *testing.T, w intake) {
			write(t, w.library()+"/Lee/2020 - FOG {Bob Ray}/x.m4b", "no sound")
		}, model.HeldTwin},
		"damaged, by the same author": {func(t *testing.T, w intake) {
			write(t, w.library()+"/Lee, Ann/x/x.m4b", "no sound")
		}, model.HeldTwin},
		"damaged, nothing alike": {func(t *testing.T, w intake) {
			write(t, w.library()+"/Eve/Rain/x.m4b", "no sound")
		}, ""},
		"no ASIN, a longer title": {tagged("Ann Lee/Fog. A Novel/x.m4b", model.Tags{"ALBUM": {"Fog. A Novel"}, "ARTIST": {"Lee, Ann"}}), model.HeldTwin},
		"no ASIN, another author": {tagged("Eve/Fog. A Novel/x.m4b", model.Tags{"ALBUM": {"Fog. A Novel"}, "ARTIST": {"Eve"}}), ""},
		"two books in one folder": {func(t *testing.T, w intake) {
			tagged("Ann Lee/a.m4b", with("ALBUM", "Rain", "ASIN", "B000000008"))(t, w)
			tagged("Ann Lee/fog.m4b", sureTags())(t, w)
		}, model.HeldTwin},
		"two books as mp3": {func(t *testing.T, w intake) {
			tagged("Eve/Cloud.mp3", model.Tags{"ALBUM": {"Cloud"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})(t, w)
			tagged("Eve/x.mp3", sureTags())(t, w)
		}, model.HeldTwin},
		"two books, one of them nameless": {func(t *testing.T, w intake) {
			tagged("Ann Lee/1.m4a", with("ALBUM", "Rain", "ASIN", "B000000008"))(t, w)
			tagged("Ann Lee/2.m4a", nil)(t, w)
		}, model.HeldAuthor},
		"no right ASIN":                {tagged("Ann Lee/Fog. A Novel/x.m4b", with("ALBUM", "Fog. A Novel", "ASIN", "9783161484100")), model.HeldTwin},
		"a name in Latin-1":            {tagged("J\xf6rg/\xdcbung/x.m4b", sureTags()), model.HeldName},
		"damaged, whose nobody knows":  {func(t *testing.T, w intake) { write(t, w.library()+"/Rain/x.m4b", "no sound") }, model.HeldAuthor},
		"nameless, whose nobody knows": {tagged("Rain/x.m4b", nil), model.HeldAuthor},
		"chapters in the titles": {func(t *testing.T, w intake) {
			for _, name := range []string{"1", "2"} {
				tagged("Ann Lee/Rain/"+name+".mp3", with("ALBUM", "Rain", "ASIN", "B000000008", "TITLE", "Chapter "+name))(t, w)
			}
		}, ""},
		"discs": {func(t *testing.T, w intake) {
			for _, name := range []string{"1", "2"} {
				tagged("Ann Lee/Rain/CD"+name+"/1.mp3", with("ALBUM", "Rain (CD "+name+")", "ASIN", "B000000008"))(t, w)
			}
		}, ""},
		"no title, the author not on top":      {tagged("Krimis/Ann Lee/01/x.m4b", nil), model.HeldTwin},
		"damaged, the author not on top":       {noSound("Krimis/Ann Lee/01/x.m4b"), model.HeldTwin},
		"no ASIN, the author only in a folder": {tagged("Krimis/Ann Lee/Fog/x.m4b", with("ASIN", "", "ARTIST", "Bob Ray")), model.HeldTwin},
		"damaged, written another way":         {func(t *testing.T, w intake) { write(t, w.library()+"/Anna Leigh/Föhn/x.m4b", "no sound") }, ""},
		"one file of two damaged": {func(t *testing.T, w intake) {
			tagged("Ann Lee/x/1.m4a", with("ALBUM", "Rain", "ASIN", "B000000008"))(t, w)
			noSound("Ann Lee/x/2.m4a")(t, w)
		}, model.HeldTwin},
		"no ASIN, the title only in the folder": {tagged("Ann Lee/Fog/x.m4b", with("ALBUM", "Rain", "ASIN", "")), model.HeldTwin},
		"clear, but one file names the other": {func(t *testing.T, w intake) {
			tagged("Eve/x/1.mp3", model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})(t, w)
			tagged("Eve/x/2.mp3", with("ASIN", "B000000008"))(t, w)
		}, model.HeldTwin},
		"no ASIN, one file with a title like it": {func(t *testing.T, w intake) {
			tagged("Eve/x/1.mp3", model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}})(t, w)
			tagged("Eve/x/2.mp3", model.Tags{"ALBUM": {"Fog. A Novel"}, "ARTIST": {"Bob"}})(t, w)
		}, model.HeldTwin},
		"no ASIN, one file by the author": {func(t *testing.T, w intake) {
			tagged("Eve/x/1.mp3", model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}})(t, w)
			tagged("Eve/x/2.mp3", model.Tags{"ALBUM": {"Sun"}, "ARTIST": {"Lee, A."}})(t, w)
		}, model.HeldTwin},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); c.check(t) })
	}
}

// Nor may what it does not have at all, as Kontor cannot hear it.
func TestAutoLockedShelf(t *testing.T) {
	for name, c := range map[string]layed{
		"locked":                              {noSound("Ann Lee/2020 - Fog/Fog.aax"), model.HeldTwin},
		"locked, only the file says it":       {noSound("Neu/1/Fog.AA"), model.HeldTwin},
		"a film, the author not on top":       {noSound("Krimis/Ann Lee/01/1.mp4"), model.HeldTwin},
		"locked, in no folder":                {noSound("Fog.aax"), model.HeldTwin},
		"locked, in no folder, another title": {noSound("Rain.aax"), ""},
		"locked, nothing alike":               {noSound("Eve/Rain/Rain.aax"), ""},
		"aaxc":                                {noSound("Ann Lee/2020 - Fog/Fog.aaxc"), model.HeldTwin},
		"m4p":                                 {noSound("Ann Lee/2020 - Fog/1.M4P"), model.HeldTwin},
		"beside what a Mac left": {func(t *testing.T, w intake) {
			for _, name := range []string{"Fog.aax", "._1.mp3", ".DS_Store"} {
				noSound("Ann Lee/2020 - Fog/"+name)(t, w)
			}
		}, model.HeldTwin},
		"only what a Mac left":    {noSound("Ann Lee/2020 - Fog/._Fog.aax"), ""},
		"a folder in Latin-1":     {noSound("J\xf6rg/\xdcbung/x.aax"), model.HeldName},
		"a file in Latin-1":       {noSound("Eve/Rain/\xdcbung.mp4"), model.HeldName},
		"no book, but in Latin-1": {noSound("Eve/\xdcbung/x.txt"), ""},
		"beside discs": {func(t *testing.T, w intake) {
			tagged("Ann Lee/Rain/CD1/1.mp3", with("ALBUM", "Rain", "ASIN", "B000000008"))(t, w)
			noSound("Ann Lee/Rain/Bonus.mp4")(t, w)
		}, ""},
		"beside discs, in Latin-1": {func(t *testing.T, w intake) {
			tagged("Eve/Rain/CD1/1.mp3", model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})(t, w)
			noSound("Eve/Rain/\xdcbung.mp4")(t, w)
		}, ""},
		"on a disc of its own": {func(t *testing.T, w intake) {
			tagged("Eve/Fog/CD1/1.mp3", model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})(t, w)
			noSound("Eve/Fog/CD2/1.aax")(t, w)
		}, model.HeldTwin},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); c.check(t) })
	}
}

// The page names the file, as the catalogue does not have it.
func TestAutoLocked(t *testing.T) {
	w, _ := newAuto(t)
	write(t, w.library()+"/Ann Lee/2020 - Fog/Fog.aax", "no sound")
	w.scanned(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if more := w.arrival(t, fogFolder).HeldMore(); more != novels+": Ann Lee/2020 - Fog/Fog.aax" {
		t.Errorf("held by %q", more)
	}
	if cards, err := w.shelves[novels].Books.Cards(); err != nil || len(cards) != 0 {
		t.Errorf("in the catalogue: %v %v", cards, err)
	}

	must(t, os.RemoveAll(w.library()+"/Ann Lee/2020 - Fog"))
	w.scanned(t)
	if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
		t.Errorf("it is gone, in the library: %s", got)
	}
}
