package plan

import (
	"errors"
	"path"
	"reflect"
	"testing"
	"time"

	"kontor/internal/model"
)

var bookTime = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// sea is a book of which all is known.
var sea = model.Book{ASIN: "B01", Title: "Sea", Authors: []string{"Ann Lee", "Cy Orr"}, Narrators: []string{"Bob Ray", "Di Fox"},
	Series: []model.BookSeries{{Name: "Water", Part: "2.5"}, {Name: "All"}}, Date: "2021-05-24", Language: "german", Description: "Wet."}

func inboxTrack(rel string) model.Track {
	return model.Track{Place: model.Place{Root: model.RootInbox, Rel: rel}}
}

// Every file of the folder leaves the inbox after the last new one is there,
// whether the m4b was joined or came from there.
func TestBook(t *testing.T) {
	const comes = 4 // m4b, cover, two texts
	joined := model.Track{Place: model.Place{Root: model.RootWork, Rel: "7/book.m4b"}}
	held := []Held{{"CD1/1.mp3", "1"}, {"CD2/2.mp3", "2"}, {"CD2/.x", "3"}, {"Sea.m4b", "4"}, {"c.png", "5"}}
	for name, track := range map[string]model.Track{"joined": joined, "ready": inboxTrack("auto/Sea/Sea.m4b")} {
		change, err := Book(sea, BookFiles{Track: track, Sum: "4", Path: "Ann/Sea/Sea.m4b", Folder: "auto/Sea/", Held: held,
			Sides: []Side{{From: inboxTrack("auto/Sea/c.png").Place, Sum: "5", Path: "Ann/Sea/cover.png"}}}, bookTime)
		if err != nil {
			t.Fatal(err)
		}
		if change.Kind != model.ChangeImport || change.Folder != "Ann/Sea" || change.Title != "Sea" || len(change.Steps) != comes+len(held) {
			t.Fatalf("%s: %+v", name, change)
		}
		if first := change.Steps[0]; first.From != track.Place || first.FromSum != "4" || !reflect.DeepEqual(first.After["SERIES-PART"], []string{"2.5"}) {
			t.Errorf("%s: %+v", name, first)
		}
		checkComing(t, change.Steps[:comes])
		checkGoing(t, change.Steps[comes:], held)

		folder, names := Drained(change)
		if folder != "auto/Sea" || len(names) != len(held) || names[1] != "CD2/2.mp3" {
			t.Errorf("%s: drained %q %q", name, folder, names)
		}
	}
}

// Every tag of the book is written, also one the m4b has already or lacks:
// another program may have it there under the same name, unseen.
func TestBookWritesAllTags(t *testing.T) {
	track := inboxTrack("auto/Sea/Sea.m4b")
	track.Tags = model.Tags{"SERIES": {"Water"}, "TITLE": {"old"}, "MOOD": {"mine"}}
	change, err := Book(sea, BookFiles{Track: track, Sum: "4", Path: "Ann/Sea/Sea.m4b", Folder: "auto/Sea", Held: []Held{{"Sea.m4b", "4"}}}, bookTime)
	if err != nil {
		t.Fatal(err)
	}
	step := change.Steps[0]
	if !reflect.DeepEqual(step.After, BookTags(sea)) {
		t.Errorf("after: %v", step.After)
	}
	if !reflect.DeepEqual(step.Before["SERIES"], []string{"Water"}) || !reflect.DeepEqual(step.Before["TITLE"], []string{"old"}) {
		t.Errorf("before: %v", step.Before)
	}
}

// checkComing makes sure these steps only put files into the library, with
// both texts.
func checkComing(t *testing.T, steps []model.Step) {
	t.Helper()
	texts := map[string]string{}
	for _, step := range steps {
		if step.Kind == model.StepMove || step.To.Root != model.RootLibrary {
			t.Errorf("%+v before the last new file", step)
		}
		if step.Kind == model.StepWrite {
			texts[path.Base(step.To.Rel)] = step.Content
		}
	}
	if want := map[string]string{"desc.txt": "Wet.\n", "reader.txt": "Bob Ray; Di Fox\n"}; !reflect.DeepEqual(texts, want) {
		t.Errorf("texts %q", texts)
	}
}

// checkGoing makes sure these steps put every file of the folder in the trash.
func checkGoing(t *testing.T, steps []model.Step, held []Held) {
	t.Helper()
	for i, step := range steps {
		want := model.Step{Kind: model.StepMove, From: inboxTrack("auto/Sea/" + held[i].Name).Place, FromSum: held[i].Sum,
			To: model.Place{Root: model.RootTrash, Rel: "20261223-100000-inbox/auto/Sea/" + held[i].Name}}
		if !reflect.DeepEqual(step, want) {
			t.Errorf("%+v, want %+v", step, want)
		}
	}
}

func TestBookRefuses(t *testing.T) {
	good := BookFiles{Track: inboxTrack("auto/Sea/1.m4b"), Path: "Ann/Sea/Sea.m4b", Folder: "auto/Sea", Held: []Held{{Name: "1.m4b"}}}
	if _, err := Book(sea, good, bookTime); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*BookFiles){
		"no files":       func(from *BookFiles) { from.Held = nil },
		"m4b forgotten":  func(from *BookFiles) { from.Held = []Held{{Name: "2.mp3"}} },
		"other folder":   func(from *BookFiles) { from.Folder = "auto/Fog" },
		"no m4b":         func(from *BookFiles) { from.Path = "Ann/Sea/Sea.mp3" },
		"from the trash": func(from *BookFiles) { from.Track.Place.Root = model.RootTrash },
		"two texts":      func(from *BookFiles) { from.Written = []Written{{Path: "Ann/Sea/Desc.txt"}} },
		"cover forgotten": func(from *BookFiles) {
			from.Sides = []Side{{From: inboxTrack("auto/Sea/c.png").Place, Path: "Ann/Sea/cover.png"}}
		},
		"cover elsewhere": func(from *BookFiles) { from.Written = []Written{{Path: "Ann/cover.png"}} },
	} {
		from := good
		spoil(&from)
		if _, err := Book(sea, from, bookTime); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBookTags(t *testing.T) {
	if got, want := BookTags(sea), (model.Tags{"TITLE": {"Sea"}, "ALBUM": {"Sea"}, "ARTIST": {"Ann Lee; Cy Orr"}, "ALBUMARTIST": {"Ann Lee; Cy Orr"},
		"COMPOSER": {"Bob Ray; Di Fox"}, "DATE": {"2021"}, "ASIN": {"B01"}, "LANGUAGE": {"german"}, "PODCASTDESC": {"Wet."}, "DESCRIPTION": nil,
		"SERIES": {"Water"}, "SERIES-PART": {"2.5"}, "TVSHOW": nil, "TVEPISODEID": nil, "GROUPING": nil, "MVNM": nil, "MVIN": nil, "PART": nil}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}

	// Of a book hardly known only an old series goes.
	now := model.Tags{"ALBUM": {"x"}, "ASIN": {"B02"}, "DESCRIPTION": {"d"}, "SERIES": {"Old"}, "SERIES-PART": {"3"}, "COMMENT": {"c"}}
	if got, want := Merge(now, BookTags(model.Book{Title: "Sea"})), (model.Tags{"ALBUM": {"Sea"}, "TITLE": {"Sea"}, "ASIN": {"B02"}, "DESCRIPTION": {"d"}, "COMMENT": {"c"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("merged %v", got)
	}
}

// A field the owner emptied goes from the file with what would be read in its
// place; one the file never had, or whose tag nobody can read, is left alone.
func TestBookEmptiedFields(t *testing.T) {
	track := inboxTrack("auto/Sea/Sea.m4b")
	track.Tags = model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann"}, "COMPOSER": {"Bob"}, "AUDIBLE_ASIN": {"B01"}, "COMMENT": {"Wet."}, "DATE": {"long ago"}, "LANGUAGE": {"german"}}
	from := BookFiles{Track: track, Sum: "4", Path: "Ann/Sea/Sea.m4b", Folder: "auto/Sea", Held: []Held{{"Sea.m4b", "4"}}, Was: ReadBook(track.Tags)}
	change, err := Book(model.Book{Title: "Sea", Authors: []string{"Ann"}, Language: "english"}, from, bookTime)
	if err != nil {
		t.Fatal(err)
	}
	want := model.Tags{"ALBUM": {"Sea"}, "TITLE": {"Sea"}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "DATE": {"long ago"}, "LANGUAGE": {"english"}}
	if got := Merge(track.Tags, change.Steps[0].After); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

// The book is the folder below that of its library, also when all its files
// lie in one folder of it.
func TestDrainedUnit(t *testing.T) {
	for from, want := range map[string]string{
		"auto/Audiobooks/Fog/CD1/1.mp3":   "auto/Audiobooks/Fog",
		"auto/Audiobooks/Fog/CD1/a/1.mp3": "auto/Audiobooks/Fog",
		"auto/Audiobooks/Fog/1.mp3":       "auto/Audiobooks/Fog",
		"auto/Audiobooks/1.mp3":           "auto/Audiobooks",
	} {
		step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: from}, To: model.Place{Root: model.RootTrash, Rel: "x"}}
		folder, names := Drained(model.Change{Steps: []model.Step{step}})
		if folder != want || len(names) != 1 || path.Join(folder, names[0]) != from {
			t.Errorf("%s: %q %q", from, folder, names)
		}
	}
}
