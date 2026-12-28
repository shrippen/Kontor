package originals

import (
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

// Only what is known to lie beside the sound of a book leaves an original sure.
func TestMatchBeside(t *testing.T) {
	for name, sure := range map[string]bool{
		"cover.JPG": true, "a.png": true, "a.jpeg": true, "a.gif": true, "a.txt": true, "a.nfo": true, "a.pdf": true,
		"a.cue": true, "a.m3u": true, "a.m3u8": true, "a.pls": true, "a.log": true, "a.sfv": true, "a.md5": true,
		"a.url": true, "a.ini": true, "Thumbs.db": true, ".DS_Store": true, "CD1/desktop.ini": true, "._01.mp3": true,
		"Sea.mka": false, "Sea.oga": false, "Sea.mp2": false, "Sea.ac3": false, "Sea.webm": false, "Sea.mkv": false,
		"Sea.iso": false, "Sea.tgz": false, "Sea.r00": false, "Sea.zip.001": false, "Sea.crdownload": false,
		"Sea.mp3.bak": false, "Sea.epub": false, "Sea": false, ".hidden": false, "CD1/.Sea.tmp": false,
	} {
		one := sounding("Buch", fog(), fogParts...)
		one.Files = append(one.Files, model.OriginalFile{File: model.File{Name: name, Size: 4 << 10}})
		want := "Buch unsure unheard Ann Lee/Fog"
		if sure {
			want = "Buch sure  Ann Lee/Fog"
		}
		if got := toldMatches(match([]model.Original{one}, []shelved{fogM4B}, allRead)); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}

	// A file of that name too large for what macOS leaves is something else.
	one := sounding("Buch", fog(), fogParts...)
	one.Files = append(one.Files, model.OriginalFile{File: model.File{Name: "._Sea.mp3", Size: 1 << 20}})
	if got := match([]model.Original{one}, []shelved{fogM4B}, allRead)[0]; got.Why != WhyUnheard {
		t.Errorf("large: %+v", got)
	}
}

// Every way ASIN, name and chapters of an original may speak of the books:
// "Ann Lee/Fog" is as long as it, "Cy Orr/Sea" is not.
//
// Tags that name another book leave it unsure whatever else proves it.
//
//	ASIN: none, that of Fog, that of Sea, one no book has
//	name: none, that of Fog, that of Sea, one no book has
//	chapters of Fog: on the borders of the files or not
func TestMatchProofs(t *testing.T) {
	asins := map[string]string{"-": "", "fog": asinFog, "sea": asinSea, "new": "B000000009"}
	names := map[string]model.BookSaid{"-": {}, "fog": fog(), "sea": {Title: "Sea", Authors: []string{"Cy Orr"}}, "new": {Title: "Ice", Authors: []string{"Di Ho"}}}
	for key, want := range map[string]string{
		"-/-": "noproof", "-/fog": "sure", "-/sea": "length", "-/new": "noproof",
		"fog/-": "sure", "fog/fog": "sure", "fog/sea": "conflict", "fog/new": "conflict",
		"sea/-": "length", "sea/fog": "conflict", "sea/sea": "length", "sea/new": "length",
		"new/-": "noproof", "new/fog": "conflict", "new/sea": "length", "new/new": "noproof",
		// with the chapters
		"-/-+": "sure", "-/fog+": "sure", "-/sea+": "conflict", "-/new+": "conflict",
		"fog/-+": "sure", "fog/fog+": "sure", "fog/sea+": "conflict", "fog/new+": "conflict",
		"sea/-+": "conflict", "sea/fog+": "conflict", "sea/sea+": "conflict", "sea/new+": "conflict",
		"new/-+": "conflict", "new/fog+": "conflict", "new/sea+": "conflict", "new/new+": "conflict",
	} {
		rest, chaptered := strings.CutSuffix(key, "+")
		asin, name, _ := strings.Cut(rest, "/")
		said := names[name]
		said.ASIN = asins[asin]
		book := fogM4B.asin(asinFog)
		if chaptered {
			book = book.chaptered(fogParts...)
		}

		got := match([]model.Original{sounding("Buch", said, fogParts...)}, []shelved{book, m4bBook("Cy Orr/Sea", 2*fogLength).asin(asinSea)}, allRead)[0]
		if why := string(got.Why); got.Kind == MatchSure && want != "sure" || got.Kind != MatchSure && why != want {
			t.Errorf("%s: %s %s, want %s", key, got.Kind, why, want)
		}
	}
}

// titled gives the book another title than its folder has.
func (b shelved) titled(title string) shelved { b.card.Title = title; return b }

// discs is an original of one file for each of these titles.
func discs(titles ...string) model.Original {
	out := sounding("Buch", model.BookSaid{}, fogParts[:len(titles)]...)
	for i, title := range titles {
		out.Files[i].Said = model.BookSaid{Title: title, Authors: []string{"Ann Lee"}, ASIN: asinFog}
	}
	return out
}

// Parts and discs: a number one side names and the other does not, or another,
// is another book.
func TestMatchNumbers(t *testing.T) {
	two, three := fogLength-9*time.Minute, fogLength
	for name, c := range map[string]struct {
		original model.Original
		book     string
		length   time.Duration
		sure     bool
	}{
		"the same disc":                {discs("Fog (CD 1)", "Fog (CD 1)"), "Fog (CD 01)", two, true},
		"another disc":                 {discs("Fog (CD 2)", "Fog (CD 2)"), "Fog (CD 1)", two, false},
		"another part":                 {discs("Fog Teil 2", "Fog Teil 2"), "Fog Teil 1", two, false},
		"the same part":                {discs("Fog Teil 1", "Fog Teil 1"), "Fog Teil 1", two, true},
		"only the original has a part": {discs("Fog Teil 1", "Fog Teil 1"), "Fog", two, false},
		"only the book has a disc":     {discs("Fog", "Fog"), "Fog (CD 1)", two, false},
		"all discs of the whole book":  {discs("Fog (CD 1)", "Fog (CD 2)", "Fog (CD 3)"), "Fog", three, true},
		"only some discs":              {discs("Fog (CD 2)", "Fog (CD 3)"), "Fog", two, false},
		"a part in words":              {discs("Fog, Part Two", "Fog, Part Two"), "Fog, Part One", two, false},
		"another episode":              {discs("Saga, Folge 2", "Saga, Folge 2"), "Saga, Folge 1", two, false},
		"the same episode":             {discs("Saga, Folge 2", "Saga, Folge 2"), "Saga, Folge 02", two, true},
		"another volume":               {discs("Saga Band 2", "Saga Band 2"), "Saga Band 1", two, false},
		"another Vol.":                 {discs("Saga, Vol. 2", "Saga, Vol. 2"), "Saga, Volume 1", two, false},
		"another Episode":              {discs("Saga - Episode 2", "Saga - Episode 2"), "Saga - Episode 1", two, false},
		"another Buch":                 {discs("Saga, Buch 2", "Saga, Buch 2"), "Saga, Book 1", two, false},
		"another number sign":          {discs("Saga #2", "Saga #2"), "Saga #1", two, false},
		"an episode within":            {discs("Saga Folge 2: Ice", "Saga Folge 2: Ice"), "Saga Folge 1: Ice", two, false},
		"volume and part turned":       {discs("Saga Band 1 Teil 2", "Saga Band 1 Teil 2"), "Saga Band 2 Teil 1", two, false},
		"a word in the title":          {discs("The Book of Fog", "The Book of Fog"), "The Book of Fog", two, true},
	} {
		book := m4bBook("Ann Lee/Fog", c.length).titled(c.book).asin(asinFog)
		got := match([]model.Original{c.original}, []shelved{book}, allRead)[0]
		if (got.Kind == MatchSure) != c.sure || !c.sure && got.Why != WhyConflict {
			t.Errorf("%s: %s %s", name, got.Kind, got.Why)
		}
	}
}

// Kontor's own folder of a volume, "Band 2 - 2021 - Fog", asks no number of an
// original that names none, and agrees with one that names it.
func TestMatchVolumeFolder(t *testing.T) {
	book := m4bBook("Ann Lee/Fog", fogLength-9*time.Minute).titled("Fog").asin(asinFog)
	book.card.Folder = "Ann Lee/Water/Band 2 - 2021 - Fog {Bob Ray}"
	for entry, sure := range map[string]bool{"Buch": true, "Band 2 - Fog": true, "Band 3 - Fog": false} {
		one := discs("Fog", "Fog")
		one.Name = entry
		if got := match([]model.Original{one}, []shelved{book}, allRead)[0]; (got.Kind == MatchSure) != sure || !sure && got.Why != WhyConflict {
			t.Errorf("%s: %s %s", entry, got.Kind, got.Why)
		}
	}
}
