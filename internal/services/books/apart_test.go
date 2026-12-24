package books

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// audio is an album and an author of a file.
type audio struct{ album, author string }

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
		"discs":             {files: []audio{{"Fog (CD 1)", "Ann"}, {"Fog (Disc 2)", "Ann"}, {"Fog - CD 3", "Ann"}, {"fog  disc 4 of 4", "Ann"}}},
		"no album":          {files: []audio{{"Fog", "Ann"}, {"", "Ann"}, {"", ""}}},
		"case and form":     {files: []audio{{"F\u00f6g", "J\u00f6rg"}, {"FO\u0308G", "jo\u0308rg"}}},
	} {
		t.Run(name, func(t *testing.T) {
			files, want := map[string]audio{}, "1 of 1"
			for i, one := range c.files {
				files["Weather/"+string(rune('1'+i))+".mp3"] = one
			}
			if c.mixed {
				want = "0 of 1, Weather mixed"
			}
			w := sound(t, files)
			if fixes, _, _, err := w.Folders(novels); err != nil || len(fixes) != 1 || fixes[0].Audio != len(files) {
				t.Fatalf("%+v %v", fixes, err)
			}
			if got := w.movesAll(t); got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
}

// A book whose sound lies in a folder of its own below its cover and texts
// would leave them behind. Pictures of an author or a series are not its.
func TestMoveBeside(t *testing.T) {
	fog := audio{"Fog", "Ann"}
	for name, c := range map[string]struct {
		book   string // the folder of the sound
		others []string
		more   string // the folder of another book
		stays  string // the file that is told, or ""
	}{
		"cover above":         {book: "Ann/Nebel/Audio", others: []string{"Ann/Nebel/cover.jpg"}, stays: "Ann/Nebel/cover.jpg"},
		"a folder beside":     {book: "Ann/Nebel/MP3", others: []string{"Ann/Nebel/Extras/map.pdf"}, stays: "Ann/Nebel/Extras/map.pdf"},
		"higher up":           {book: "Ann/Nebel/a/b", others: []string{"Ann/Nebel/desc.txt"}, stays: "Ann/Nebel/desc.txt"},
		"in the wanted":       {book: "Ann/Fog/Audio", others: []string{"Ann/Fog/desc.txt"}, stays: "Ann/Fog/desc.txt"},
		"the author":          {book: "Ann/Nebel", others: []string{"Ann/folder.jpg"}},
		"the author and more": {book: "Books/ANN/Nebel", others: []string{"Books/ANN/author.jpg", "Books/list.txt"}},
		"another book there":  {book: "Old/Nebel", others: []string{"Old/folder.jpg"}, more: "Old/Sea"},
		"in another book":     {book: "Ann/Old/Nebel", others: []string{"Ann/Old/desc.txt"}, more: "Ann/Old"},
		"of the system":       {book: "Ann/Nebel/Audio", others: []string{"Ann/Nebel/Thumbs.db", "Ann/Nebel/.DS_Store"}},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]audio{c.book + "/a.m4b": fog}
			if c.more != "" {
				files[c.more+"/a.m4b"] = audio{"Sea", ""}
			}
			w := sound(t, files, c.others...)
			got := w.movesAll(t)
			now, err := w.Fixing(novels)
			if err != nil {
				t.Fatal(err)
			}
			if c.stays == "" {
				if got != "1 of 1" {
					t.Error(got, now.Skipped)
				}
				return
			}
			if len(now.Skipped) != 1 || now.Skipped[0].Why != fixBeside || now.Skipped[0].Err != c.stays {
				t.Errorf("%s: %+v", got, now.Skipped)
			}
		})
	}
}

// The folder of a series is that, unless the book has the same name.
func TestMoveBesideSeries(t *testing.T) {
	for title, want := range map[string]string{"Fog": "1 of 1", "Rain": "0 of 1, Audio beside"} {
		w := newIntake(t)
		testkit.Audio(t, w.annPath("Rain/Audio/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}, "SERIES": {"Rain"}})
		write(t, w.annPath("Rain/folder.jpg"), "a picture")
		w.rescan(t)
		w.holding(t)()
		if got := w.movesAll(t); got != want {
			t.Errorf("%s: %s", title, got)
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
	if fixes, _, _, err := w.Folders(novels); err != nil || len(fixes) != 1 || fixes[0].Want != tagged+"/Ice" {
		t.Errorf("%+v %v", fixes, err)
	}
}
