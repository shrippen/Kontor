package bookcare

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// sound writes the files of the library, name → tags, with others, and reads it.
func sound(t *testing.T, files map[string]audio, others ...string) intake {
	t.Helper()
	w := newIntake(t)
	for name, one := range files {
		tags := model.Tags{}
		if one.album != "" {
			tags["ALBUM"] = []string{one.album}
		}
		if one.author != "" {
			tags["ARTIST"] = []string{one.author}
		}
		testkit.Audio(t, filepath.Join(w.library(), name), tags)
	}
	for _, name := range others {
		write(t, filepath.Join(w.library(), name), "beside")
	}
	w.rescan(t)
	w.holding(t)()
	return w
}

// movesAll moves what is offered and says what became of it.
func (w intake) movesAll(t *testing.T) string {
	t.Helper()
	picks, _, _ := w.moves(t)
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	return w.ended(t)
}

// Files that name different books stay together where they are; what only
// writes one book in several ways is one.
func TestMoveMixed(t *testing.T) {
	for name, c := range map[string]struct {
		files []audio
		mixed bool
	}{
		"two books":         {files: []audio{{"Fog", "Ann"}, {"Sea", "Bob"}}, mixed: true},
		"two of one author": {files: []audio{{"Fog", "Ann"}, {"Sea", "Ann"}}, mixed: true},
		"one title of two":  {files: []audio{{"Fog", "Ann"}, {"Fog", "Bob"}}, mixed: true},
		"chapters as album": {files: []audio{{"1. Rain", "Ann"}, {"2. Sun", "Ann"}}, mixed: true},
		"an author unknown": {files: []audio{{"Fog", "Ann"}, {"", "Bob"}}, mixed: true},
		"discs":             {files: []audio{{"Fog (CD 1)", "Ann"}, {"Fog (Disc 2)", "Ann"}, {"Fog - CD 3", "Ann"}, {"fog  disc 4 of 4", "Ann"}, {"Fog_CD5", "Ann"}, {"Fog (CD 6) [Whole]", "Ann"}}},
		"discs, two titles": {files: []audio{{"Saga CD 1 (Fog)", "Ann"}, {"Saga CD 2 (Sea)", "Ann"}}, mixed: true},
		"disc and a title":  {files: []audio{{"(CD 1) (Fog)", "Ann"}, {"Sea", "Ann"}}, mixed: true},
		"discs first":       {files: []audio{{"CD1 - Fog", "Ann"}, {"CD 2: Fog", "Ann"}, {"Fog, 3. CD", "Ann"}}},
		"authors, order":    {files: []audio{{"Fog", "Ann; Bob"}, {"Fog", "bob; ann"}}},
		"no album":          {files: []audio{{"Fog", "Ann"}, {"", "Ann"}, {"", ""}}},
		"case and form":     {files: []audio{{"F\u00f6g", "J\u00f6rg"}, {"FO\u0308G", "jo\u0308rg"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files, want := map[string]audio{}, "1 of 1"
			for i, one := range c.files {
				files["Weather/"+string(rune('1'+i))+".mp3"] = one
			}
			if c.mixed {
				want = "0 of 1, Weather mixed"
			}
			w := sound(t, files)
			if fixes, _ := w.offers(t); len(fixes) != 1 || fixes[0].Audio != len(files) {
				t.Fatalf("%+v", fixes)
			}
			if got := w.movesAll(t); got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
}

// layout is one way books lie in folders, with what lies above them.
type layout struct {
	books map[string]audio
	above string // files there, "a|b", or ""
	want  string // what becomes of the run
	stays string // the files outside the wanted folders afterwards, if all went
}

// However books lie in folders: either all that may be a book's goes along, or
// it stays with the reason, the same in each run. Only pictures of an author or
// a series, what a system leaves, and files of other books may stay behind.
func TestMoveLayouts(t *testing.T) {
	fog := audio{"Fog", "Ann"}
	one := func(folder string) map[string]audio { return map[string]audio{folder + "/a.m4b": fog} }
	discs := map[string]audio{"Ann/Nebel/CD1/1.mp3": fog, "Ann/Nebel/CD2/1.mp3": fog}
	apart := map[string]audio{"Ann/Nebel/Nebel CD1/1.mp3": {"Fog (CD 1)", "Ann"}, "Ann/Nebel/Nebel CD2/1.mp3": {"Fog (CD 2)", "Ann"}}
	bonus := map[string]audio{"Ann/Nebel/Audio/a.m4b": fog, "Ann/Nebel/Bonus/b.mp3": {"Interview", "Ann"}}
	crime := map[string]audio{"Krimi/x/a.m4b": fog, "Krimi/y/a.m4b": {"Sea", "Bob"}, "Krimi/z/a.m4b": {"Sun", "Cid"}}
	turned := map[string]audio{"Lee, Ann/x/a.m4b": {"Fog", "Ann Lee"}, "Lee, Ann/y/a.m4b": {"Sea", "Ann Lee"}}
	inner := map[string]audio{"Ann/Old/a.m4b": {"Sea", "Ann"}, "Ann/Old/Nebel/a.m4b": fog}
	for name, c := range map[string]layout{
		"author/book":               {books: one("Ann/x"), want: "1 of 1"},
		"author/book, picture":      {books: one("Ann/x"), above: "Ann/folder.jpg", want: "1 of 1", stays: "Ann/folder.jpg"},
		"author/book, text":         {books: one("Ann/x"), above: "Ann/desc.txt", want: "0 of 1, x beside Ann/desc.txt"},
		"author/book/audio":         {books: one("Ann/Nebel/Audio"), want: "1 of 1"},
		"author/book/audio, cover":  {books: one("Ann/Nebel/Audio"), above: "Ann/Nebel/cover.jpg", want: "0 of 1, Audio beside Ann/Nebel/cover.jpg"},
		"author/book/audio, extras": {books: one("Ann/Nebel/Audio"), above: "Ann/Nebel/Extras/map.pdf", want: "0 of 1, Audio beside Ann/Nebel/Extras/map.pdf"},
		"author/book/audio, system": {books: one("Ann/Nebel/Audio"), above: "Ann/Nebel/Thumbs.db|Ann/Nebel/.DS_Store", want: "1 of 1", stays: "Ann/Nebel/.DS_Store|Ann/Nebel/Thumbs.db"},
		"author/book/a/b, text":     {books: one("Ann/Nebel/a/b"), above: "Ann/Nebel/desc.txt", want: "0 of 1, b beside Ann/Nebel/desc.txt"},
		"wanted/audio, text":        {books: one("Ann/Fog/Audio"), above: "Ann/Fog/desc.txt", want: "0 of 1, Audio beside Ann/Fog/desc.txt"},
		"author/book/CDn":           {books: discs, want: "1 of 1"},
		"author/book/CDn, both":     {books: discs, above: "Ann/Nebel/cover.jpg|Ann/Nebel/desc.txt", want: "1 of 1"},
		"author/book/book CDn":      {books: apart, want: "0 of 2, Nebel CD1 parts, Nebel CD2 parts"},
		"author/book/book CDn, pic": {books: apart, above: "Ann/Nebel/cover.jpg", want: "0 of 2, Nebel CD1 parts, Nebel CD2 parts"},
		"author/book/bonus":         {books: bonus, want: "2 of 2"},
		"author/book/bonus, cover":  {books: bonus, above: "Ann/Nebel/cover.jpg", want: "0 of 2, Audio beside Ann/Nebel/cover.jpg, Bonus beside Ann/Nebel/cover.jpg"},
		"author/book/bonus, text":   {books: bonus, above: "Ann/Nebel/desc.txt", want: "0 of 2, Audio beside Ann/Nebel/desc.txt, Bonus beside Ann/Nebel/desc.txt"},
		"many/book":                 {books: crime, want: "3 of 3"},
		"many/book, picture":        {books: crime, above: "Krimi/folder.jpg", want: "0 of 3, x beside Krimi/folder.jpg, y beside Krimi/folder.jpg, z beside Krimi/folder.jpg"},
		"many/book, author.jpg":     {books: crime, above: "Krimi/author.jpg", want: "3 of 3", stays: "Krimi/author.jpg"},
		"last, first/book":          {books: turned, want: "2 of 2"},
		"last, first/book, author":  {books: turned, above: "Lee, Ann/Artist.PNG", want: "2 of 2", stays: "Lee, Ann/Artist.PNG"},
		"last, first/book, picture": {books: turned, above: "Lee, Ann/folder.jpg", want: "0 of 2, x beside Lee, Ann/folder.jpg, y beside Lee, Ann/folder.jpg"},
		"book/book":                 {books: inner, want: "1 of 2, Old holds"},
		"author/a/b/c, folders":     {books: one("Ann/Nebel/Audio/MP3"), above: "Ann/Nebel/Cover/cover.jpg|Ann/Nebel/Text/desc.txt", want: "0 of 1, MP3 beside Ann/Nebel/Cover/cover.jpg Ann/Nebel/Text/desc.txt"},
		"author/a/b/c, one folder":  {books: one("Ann/Nebel/Audio/M4B"), above: "Ann/Nebel/Extras/map.pdf", want: "0 of 1, M4B beside Ann/Nebel/Extras/map.pdf"},
		"author/audio, extras":      {books: one("Ann/MP3"), above: "Ann/Extras/map.pdf", want: "0 of 1, MP3 beside Ann/Extras/map.pdf"},
		"author/audio, scans":       {books: one("Ann/MP3"), above: "Ann/Scans/1.jpg", want: "0 of 1, MP3 beside Ann/Scans/1.jpg"},
		"author/book/audio, hidden": {books: one("Ann/Nebel/Audio"), above: "Ann/Nebel/.extra/deep/map.pdf|Ann/.note", want: "0 of 1, Audio beside Ann/Nebel/.extra/deep/map.pdf Ann/.note"},
		"author/books, desktop":     {books: map[string]audio{"Ann/a/a.m4b": fog, "Ann/b/a.m4b": {"Sea", "Ann"}}, above: "Ann/.directory|Ann/.nomedia", want: "2 of 2", stays: "Ann/.directory|Ann/.nomedia"},
		"many/book, synology":       {books: crime, above: "Krimi/@eaDir/x/t.jpg", want: "3 of 3", stays: "Krimi/@eaDir/x/t.jpg"},
		"book in another's":         {books: inner, above: "Ann/Old/desc.txt|Ann/Old/Extras/map.pdf", want: "1 of 2, Old holds"},
		"loose above, cover":        {books: map[string]audio{"Krimi/deep/a.m4b": {"Sea", "Bob"}, "Krimi/deep/Nebel/Audio/a.m4b": fog}, above: "Krimi/deep/Nebel/cover.jpg|Krimi/deep/Nebel/desc.txt", want: "0 of 2, deep holds, Audio beside Krimi/deep/Nebel/cover.jpg Krimi/deep/Nebel/desc.txt"},
		"in a placed book, text":    {books: map[string]audio{"Bob/Sea/a.m4b": {"Sea", "Bob"}, "Bob/Sea/Nebel/Audio/a.m4b": fog}, above: "Bob/Sea/Nebel/desc.txt", want: "0 of 1, Audio beside Bob/Sea/Nebel/desc.txt"},
		"loose in a top folder":     {books: map[string]audio{"Krimi/loose.m4b": {"Ice", "Cid"}, "Krimi/x/a.m4b": fog, "Krimi/y/a.m4b": {"Sea", "Bob"}}, above: "Krimi/desc.txt", want: "2 of 3, Krimi holds"},
		"beside other books":        {books: map[string]audio{"Ann/x/a.m4b": fog, "Ann/Sea/a.m4b": {"Sea", "Ann"}}, above: "Ann/Sea/Extras/map.pdf|Bob/map.pdf|map.pdf", want: "1 of 1", stays: "Bob/map.pdf|map.pdf"},
		"beside a series":           {books: map[string]audio{"Ann/x/a.m4b": fog, "Ann/Rain/y/a.m4b": {"Sea", "Ann"}}, above: "Ann/Rain/Extras/map.pdf", want: "1 of 2, y beside Ann/Rain/Extras/map.pdf", stays: "Ann/Rain/Extras/map.pdf"},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); c.check(t, sound(t, c.books, others(c.above)...)) })
	}
}

// others are the files of a list: "a|b".
func others(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == '|' })
}

func (c layout) check(t *testing.T, w intake) {
	t.Helper()
	before := testkit.Tree(t, w.library())
	for range 2 {
		if got := w.movesTold(t); got != c.want {
			t.Fatalf("%s, want %s", got, c.want)
		}
		if strings.HasPrefix(c.want, "0 ") != maps.Equal(testkit.Tree(t, w.library()), before) {
			t.Fatal("moved, or not")
		}
		if !strings.HasPrefix(c.want, "0 ") {
			break
		}
		w.rescan(t)
	}
	if strings.HasPrefix(c.want, "0 ") {
		return
	}

	names, err := scan.Every(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: "."})
	if err != nil {
		t.Fatal(err)
	}
	w.rescan(t)
	cards, err := w.Cards(novels)
	if err != nil {
		t.Fatal(err)
	}
	left := slices.DeleteFunc(names, func(name string) bool {
		return name == scan.MarkName || slices.ContainsFunc(cards, func(book model.BookEntry) bool { return model.LiesBelow(name, book.Folder) })
	})
	if got := strings.Join(left, "|"); got != c.stays {
		t.Errorf("left behind: %q", got)
	}
}

// movesTold is movesAll with all that stays, by the list or the run, and the
// files each reason names.
func (w intake) movesTold(t *testing.T) string {
	t.Helper()
	fixes, left := w.offers(t)
	now, err := Fixing{}, error(nil)
	if len(fixes) > 0 {
		w.movesAll(t)
		if now, err = w.Fixing(novels); err != nil {
			t.Fatal(err)
		}
	}
	out := fmt.Sprintf("%d of %d", now.Done, now.Total+len(left))
	for _, one := range append(left, now.Skipped...) {
		out += fmt.Sprintf(", %s %s", filepath.Base(one.Folder), one.Why)
		for _, files := range one.Beside {
			out += " " + strings.Join(files.Files, " ")
		}
	}
	return out
}

// The folder of a series may keep its picture, but no text, and no picture when
// the book has the same name.
func TestMoveLayoutsSeries(t *testing.T) {
	for name, c := range map[string]struct{ folder, title, above, want, stays string }{
		"series/book":           {folder: "x", title: "Fog", want: "1 of 1"},
		"series/book, picture":  {folder: "x", title: "Fog", above: "folder.jpg", want: "1 of 1", stays: "Ann/Rain/folder.jpg"},
		"series/book, text":     {folder: "x", title: "Fog", above: "desc.txt", want: "0 of 1, x beside Ann/Rain/desc.txt"},
		"series/audio, both":    {folder: "MP3", title: "Rain 1", above: "cover.jpg|desc.txt", want: "0 of 1, MP3 beside Ann/Rain/desc.txt"},
		"series = title":        {folder: "MP3", title: "Rain", want: "1 of 1"},
		"series = title, cover": {folder: "MP3", title: "Rain", above: "cover.jpg", want: "0 of 1, MP3 beside Ann/Rain/cover.jpg"},
		"series/audio, extras":  {folder: "MP3", title: "Rain 1", above: "Extras/map.pdf", want: "0 of 1, MP3 beside Ann/Rain/Extras/map.pdf"},
		"series/audio, scans":   {folder: "MP3", title: "Rain 1", above: "Scans/1.jpg", want: "0 of 1, MP3 beside Ann/Rain/Scans/1.jpg"},
		"series = title, disc":  {folder: "MP3", title: "Rain (CD 1)", above: "cover.jpg", want: "0 of 1, MP3 beside Ann/Rain/cover.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newIntake(t)
			testkit.Audio(t, w.annPath("Rain/"+c.folder+"/a.m4b"), model.Tags{"ALBUM": {c.title}, "ARTIST": {"Ann"}, "SERIES": {"Rain"}})
			for _, file := range others(c.above) {
				write(t, w.annPath("Rain/"+file), "above")
			}
			w.rescan(t)
			w.holding(t)()
			layout{want: c.want, stays: c.stays}.check(t, w)
		})
	}
}

// Parts of one book in folders of their own all stay, as the list says already;
// books of a series do not.
func TestMoveParts(t *testing.T) {
	for _, c := range []struct {
		one, two audio
		folder   string // of the second, beside that of the first
		parts    bool
		taken    bool // for copies of one part no advice to join them
	}{
		{one: audio{"Fog (CD 1)", "Ann"}, two: audio{"fog - Disc 2", "ann"}, parts: true},
		{one: audio{"Fog Teil 1", "Ann"}, two: audio{"Fog, Teil 2", "Ann"}, parts: true},
		{one: audio{"Fog (Part I)", "Ann"}, two: audio{"Fog (Part II)", "Ann"}, parts: true},
		{one: audio{"Fog_CD1", "Ann"}, two: audio{"Fog (CD 2) [Whole]", "Ann"}, parts: true},
		{one: audio{"Fog", "Ann"}, two: audio{"Fog CD 2", "Ann"}, parts: true},
		{one: audio{"Fog, 1. Teil", "Ann"}, two: audio{"Fog, 2. Teil", "Ann"}, parts: true},
		{one: audio{"Fog, Pt. 1", "Ann"}, two: audio{"Fog Pt 2", "Ann"}, parts: true},
		{one: audio{"Fog Teil 1", "Ann"}, two: audio{"Fog, 2. Teil", "Ann"}, parts: true},
		{one: audio{"CD1 - Fog", "Ann"}, two: audio{"CD2 - Fog", "Ann"}, parts: true},
		{one: audio{"CD 1", "Ann"}, two: audio{"CD 2", "Ann"}, parts: true},
		{one: audio{"(CD 1) (Fog)", "Ann"}, two: audio{"(CD 2) (Sea)", "Ann"}},
		{one: audio{"Saga, Teil 1, Der Nebel", "Ann"}, two: audio{"Saga, Teil 2, Die See", "Ann"}},
		{one: audio{"Saga, Teil 1 (Fog)", "Ann"}, two: audio{"Saga, Teil 2 (Sea)", "Ann"}},
		{one: audio{"Saga, Teil 1 (Fog)", "Ann"}, two: audio{"Saga, Teil 1 (Sea)", "Ann"}},
		{one: audio{"Fog, Teil 1 (whole)", "Ann"}, two: audio{"Fog, Teil 2 (Whole)", "Ann"}, parts: true},
		{one: audio{"Fog, Teil 1 (whole)", "Ann"}, two: audio{"Fog, Teil 2", "Ann"}, parts: true},
		{one: audio{"Fog Teil 1", "Ann; Bob"}, two: audio{"Fog Teil 2", "bob; ann"}, parts: true},
		{one: audio{"Fog Teil 1", "Ann"}, two: audio{"Fog Teil 1", "Ann"}, taken: true},
		{one: audio{"Fog Teil 1", "Ann"}, two: audio{"Fog, 01. Teil", "Ann"}},
		{one: audio{"Fog Part II", "Ann"}, two: audio{"Fog Part 2", "Ann"}},
		{one: audio{"Fog Band 1", "Ann"}, two: audio{"Fog Band 2", "Ann"}},
		{one: audio{"Fog 1", "Ann"}, two: audio{"Fog 2", "Ann"}},
		{one: audio{"Fog Teil 1", "Ann"}, two: audio{"Fog Teil 2", "Bob"}},
		{one: audio{"Fog Teil 1", "Ann"}, two: audio{"Fog Teil 2", "Ann"}, folder: "Other/b"},
	} {
		second := cmp.Or(c.folder, "Ann/b")
		w := sound(t, map[string]audio{"Ann/a/1.mp3": c.one, second + "/1.mp3": c.two})
		_, moves, stays := w.moves(t)
		want := ""
		if c.parts {
			want = "Ann/a parts, " + second + " parts, "
		} else if c.taken {
			want = "Ann/a taken, Ann/b taken, "
		}
		if stays != want || (moves == "") != (want != "") {
			t.Errorf("%v, %v: %q | %q", c.one, c.two, moves, stays)
		}
	}
}

// An author whose folder is written in the other Unicode form gets no second
// one that looks the same.
func TestMoveSameForm(t *testing.T) {
	const old, tagged = "Mu\u0308ller", "M\u00fcller"
	w := sound(t, map[string]audio{old + "/Fog/Fog.m4b": {"Fog", tagged}, old + "/x/Sea.m4b": {"Sea", tagged}, "y/Rain.m4b": {"Rain", tagged}})
	if got := w.movesAll(t); got != "2 of 2" {
		t.Error(got)
	}
	names, err := scan.Every(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: old})
	if err != nil || !slices.Equal(names, []string{"Fog/Fog.m4b", "Rain/Rain.m4b", "Sea/Sea.m4b"}) {
		t.Errorf("%q %v", names, err)
	}
	if _, err := os.Stat(filepath.Join(w.library(), tagged)); err == nil {
		t.Error("a second folder")
	}

	// Where both are there already, the tags decide.
	testkit.Audio(t, filepath.Join(w.library(), tagged, "Sun/Sun.m4b"), model.Tags{"ALBUM": {"Sun"}, "ARTIST": {tagged}})
	testkit.Audio(t, filepath.Join(w.library(), "z/Ice.m4b"), model.Tags{"ALBUM": {"Ice"}, "ARTIST": {tagged}})
	w.rescan(t)
	if fixes, _ := w.offers(t); len(fixes) != 1 || fixes[0].Want != tagged+"/Ice" {
		t.Errorf("%+v", fixes)
	}
}
