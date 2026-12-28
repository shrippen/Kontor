package books

import (
	"errors"
	"path"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

const heap = "auto/Audiobooks/Weather"

// audio is what a file names.
type audio struct{ album, author string }

// heaped lays files, 1.mp3 and so on, into one folder of the inbox.
func (w intake) heaped(t *testing.T, files []audio) {
	t.Helper()
	for i, one := range files {
		tags := model.Tags{}
		if one.album != "" {
			tags["ALBUM"] = []string{one.album}
		}
		if one.author != "" {
			tags["ARTIST"] = []string{one.author}
		}
		testkit.Audio(t, w.path(heap+"/"+string(rune('1'+i))+".mp3"), tags)
	}
	w.pass(t)
}

// Files that name different books are not taken in as one unasked; what only
// writes one book in several ways is one.
func TestStoreMixed(t *testing.T) {
	for name, c := range map[string]struct {
		files []audio
		mixed bool
	}{
		"two books":            {files: []audio{{"Fog", "Ann"}, {"Sea", "Bob"}}, mixed: true},
		"two of one author":    {files: []audio{{"Fog", "Ann"}, {"Sea", "Ann"}}, mixed: true},
		"one title of two":     {files: []audio{{"Fog", "Ann"}, {"Fog", "Bob"}}, mixed: true},
		"chapters as album":    {files: []audio{{"1. Rain", "Ann"}, {"2. Sun", "Ann"}}, mixed: true},
		"narrator as artist":   {files: []audio{{"Fog", "Ann"}, {"Fog", "Ann"}, {"Fog", "Rob"}}, mixed: true},
		"an author unknown":    {files: []audio{{"Fog", "Ann"}, {"", "Bob"}}, mixed: true},
		"discs":                {files: []audio{{"Fog (CD 1)", "Ann"}, {"Fog (Disc 2)", "Ann"}, {"Fog - CD 3", "Ann"}, {"fog  disc 4 of 4", "Ann"}, {"Fog_CD5", "Ann"}, {"Fog (CD 6) [Whole]", "Ann"}}},
		"discs, title behind":  {files: []audio{{"Saga CD 1 (Fog)", "Ann"}, {"Saga CD 2 (Sea)", "Ann"}}, mixed: true},
		"discs, title in []":   {files: []audio{{"Krimi (CD 1) [Fog]", "Ann"}, {"Krimi (CD 1) [Sea]", "Ann"}}, mixed: true},
		"disc comma title":     {files: []audio{{"Saga (CD 1, Fog)", "Ann"}, {"Saga (CD 2, Sea)", "Ann"}}, mixed: true},
		"discs first, two":     {files: []audio{{"CD1 - Fog", "Ann"}, {"CD1 - Sea", "Ann"}}, mixed: true},
		"disc, title in ()":    {files: []audio{{"(CD 1) (Fog)", "Ann"}, {"Sea", "Ann"}}, mixed: true},
		"discs, title in ()":   {files: []audio{{"(CD 1) (Fog)", "Ann"}, {"(CD 2) (Fog)", "Ann"}, {"Fog", "Ann"}}},
		"disc in a word":       {files: []audio{{"Disc One", "Ann"}, {"Disc Two", "Ann"}}, mixed: true},
		"discs, unabridged":    {files: []audio{{"Fog (CD 1) [Whole]", "Ann"}, {"Fog (CD 2) [whole]", "Ann"}, {"Fog (CD 3)", "Ann"}}},
		"discs, comma":         {files: []audio{{"Fog (Disc 1 of 2, Unabridged)", "Ann"}, {"Fog (Disc 2 of 2, Unabridged)", "Ann"}}},
		"discs alone":          {files: []audio{{"CD 1", "Ann"}, {"[CD 2/3]", "Ann"}, {"Disc 3", "Ann"}}},
		"discs first":          {files: []audio{{"CD1 - Fog", "Ann"}, {"CD 2: Fog", "Ann"}, {"(CD 3) Fog", "Ann"}, {"Fog", "Ann"}}},
		"authors, case":        {files: []audio{{"Fog", "Ann; Bob"}, {"Fog", "Bob; ann"}, {"Fog", "ann; Bob"}}},
		"authors, form":        {files: []audio{{"Fog", "Paul; \u00d6rn"}, {"Fog", "Paul; O\u0308rn"}}},
		"no album":             {files: []audio{{"Fog", "Ann"}, {"", "Ann"}, {"", ""}}},
		"case and form":        {files: []audio{{"F\u00f6g", "J\u00f6rg"}, {"FO\u0308G", "jo\u0308rg"}}},
		"authors, other order": {files: []audio{{"Fog", "Ann; Bob"}, {"Fog", "Bob; Ann"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newIntake(t)
			w.heaped(t, c.files)
			found := w.planned(t, heap, model.Book{Title: "Fog", Authors: []string{"Ann"}})
			err := w.AskStore(heap, found.Change.ID)
			w.idle(t)
			if stays := len(w.tree(t, novels, model.RootLibrary)) == 0; stays != c.mixed || (err != nil) != c.mixed {
				t.Errorf("not taken in: %v, %v", stays, err)
			}
		})
	}
}

// An author in the library is found again in the other Unicode form, also by a
// book that is there already: two folders would look the same.
func TestStoreSameForm(t *testing.T) {
	const one, two = "J\u00f6rg", "Jo\u0308rg"
	for name, c := range map[string]struct{ there, author, title, want string }{
		"apart there":    {there: two + "/Sea/Sea.m4b", author: one, title: "Fog", want: two + "/Fog/Fog.m4b"},
		"as one there":   {there: one + "/Sea/Sea.m4b", author: two, title: "Fog", want: one + "/Fog/Fog.m4b"},
		"the book there": {there: two + "/" + two + "/" + two + ".m4b", author: one, title: one},
		"another":        {there: "Jorg/Sea/Sea.m4b", author: one, title: "Fog", want: one + "/Fog/Fog.m4b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newIntake(t)
			testkit.Audio(t, path.Join(w.folders[novels][model.RootLibrary], c.there), nil)
			w.heaped(t, []audio{{c.title, c.author}})
			if err := w.AskPreview(heap, nil); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			found := w.arrival(t, heap)
			if c.want == "" {
				if found.Change != nil {
					t.Error("a second folder for a book that is there")
				}
				return
			}
			if found.Change == nil {
				t.Fatal(found.Failed)
			}
			w.stored(t, found)
			if got := names(w.tree(t, novels, model.RootLibrary)); !strings.Contains(got, c.want) {
				t.Errorf("%+q", got)
			}
		})
	}
}

// said is the word of the owner for what the page shows now.
func (w intake) said(t *testing.T) string {
	t.Helper()
	found := w.arrival(t, heap)
	if found.Mix == nil {
		t.Fatal("nothing to ask about")
	}
	return found.Mix.Seen()
}

// The word of the owner holds for what he was shown: files that came since,
// and another preview, need another.
func TestStoreMixedAsked(t *testing.T) {
	w := newIntake(t)
	w.heaped(t, []audio{{"1. Rain", "Ann"}, {"2. Sun", "Ann"}})
	found := w.planned(t, heap, model.Book{Title: "Fog", Authors: []string{"Ann"}})
	if mix := found.Mix; mix == nil || !mix.Titles || mix.Authors || len(mix.Groups) != 2 || mix.Groups[1].Files[0] != "2.mp3" {
		t.Errorf("%+v", mix)
	}
	shown, old := w.said(t), found.Change.ID
	if err := w.StoreMixed(heap, old, "another"); !errors.Is(err, ErrMixed) {
		t.Errorf("a word for something else: %v", err)
	}

	testkit.Audio(t, w.path(heap+"/3.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	w.pass(t)
	if err := w.StoreMixed(heap, old, shown); !errors.Is(err, ErrNoPreview) {
		t.Errorf("another file, and the old preview: %v", err)
	}
	found = w.planned(t, heap, model.Book{Title: "Fog", Authors: []string{"Ann"}})
	if err := w.StoreMixed(heap, found.Change.ID, shown); !errors.Is(err, ErrMixed) {
		t.Errorf("another file, and the old word: %v", err)
	}
	if err := w.StoreMixed(heap, found.Change.ID, w.said(t)); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if got := names(w.tree(t, novels, model.RootLibrary)); !strings.Contains(got, "Ann/Fog/Fog.m4b") {
		t.Errorf("library %q", got)
	}
}

// A book listed before Kontor kept what each file names is read again, with its
// preview kept, and not taken in until then.
func TestStoreMixedOldList(t *testing.T) {
	w := newIntake(t)
	w.heaped(t, []audio{{"Fog", "Ann"}, {"Sea", "Bob"}})
	found := w.planned(t, heap, model.Book{Title: "Fog", Authors: []string{"Ann"}})
	if _, err := w.db.Exec("UPDATE waiting_books SET entry = json_remove(entry, '$.Files[0].Said', '$.Files[1].Said')"); err != nil {
		t.Fatal(err)
	}
	if err := w.AskStore(heap, found.Change.ID); !errors.Is(err, ErrNotNow) {
		t.Errorf("nobody knows what the files name: %v", err)
	}
	if err := w.changes[novels].Apply(found.Change.ID); !errors.Is(err, ErrNotNow) {
		t.Errorf("the same on the command line: %v", err)
	}
	w.pass(t)
	if err := w.AskStore(heap, found.Change.ID); !errors.Is(err, ErrMixed) {
		t.Errorf("read again: %v", err)
	}
}

// Loose files beside a folder that is no disc may be a book of their own, whatever
// they name: the owner is asked. Discs are not.
func TestStoreBeside(t *testing.T) {
	for name, c := range map[string]struct {
		files  []string
		beside bool
	}{
		"a folder":         {files: []string{"1.mp3", "Sea/1.mp3"}, beside: true},
		"one deeper":       {files: []string{"1.mp3", "CD1/Sea/1.mp3"}, beside: true},
		"below a folder":   {files: []string{"Fog/1.mp3", "Fog/Sea/1.mp3"}, beside: true},
		"discs":            {files: []string{"1.mp3", "CD1/1.mp3", "Disc 2/1.mp3"}},
		"folders alone":    {files: []string{"Fog/1.mp3", "Sea/1.mp3"}},
		"one folder alone": {files: []string{"Fog/1.mp3"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newIntake(t)
			for _, file := range c.files {
				testkit.Audio(t, w.path(heap+"/"+file), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
			}
			w.pass(t)
			found := w.planned(t, heap, model.Book{Title: "Fog", Authors: []string{"Ann"}})
			err := w.AskStore(heap, found.Change.ID)
			if errors.Is(err, ErrMixed) != c.beside || (found.Mix != nil && found.Mix.Beside) != c.beside {
				t.Fatalf("%v, %+v", err, found.Mix)
			}
			if !c.beside {
				return
			}
			if len(found.Mix.Groups) != 2 {
				t.Errorf("groups %+v", found.Mix.Groups)
			}
			if err := w.StoreMixed(heap, found.Change.ID, w.said(t)); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			if len(w.tree(t, novels, model.RootLibrary)) == 0 {
				t.Error("a yes counts for nothing")
			}
		})
	}
}

// Who registers no guard moves no original: services/originals is the one.
func TestRetireWithoutGuard(t *testing.T) {
	retiring := model.Change{Kind: model.ChangeShelve, Steps: []model.Step{{From: model.Place{Root: model.RootBackup, Rel: "Fog/1.mp3"}}}}
	if !retiring.Retires() {
		t.Fatal("not a change that retires")
	}
	s := New(nil)
	if err := s.mayStore(retiring); !errors.Is(err, ErrNoBackup) {
		t.Errorf("%v", err)
	}
	asked := errors.New("asked")
	s.GuardRetire(func(model.Change) error { return asked })
	if err := s.mayStore(retiring); !errors.Is(err, asked) {
		t.Errorf("%v", err)
	}
}
