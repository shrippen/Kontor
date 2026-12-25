package apply_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/audio"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// The tags of a book leave its chapters as they are, and all come back as audiobookshelf
// looks for them.
func TestChaptersStayInBook(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootWork] = t.TempDir()
	from := filepath.Join(folders[model.RootWork], "x.m4b")
	testkit.Audio(t, from, model.Tags{"TITLE": {"old"}, "TVSHOW": {"old"}, "GROUPING": {"old #1"}, "DESCRIPTION": {"old"}})
	tags := plan.BookTags(model.Book{ASIN: "B01", Title: "Sea", Authors: []string{"Ann", "Cy"}, Narrators: []string{"Bob"}, Date: "2021-05-24",
		Series: []model.BookSeries{{Name: "Water", Part: "2.5"}}, Language: "german", Description: strings.Repeat("Wet.\n\n", 9_000)})
	step := model.Step{Kind: model.StepCopy, From: place(model.RootWork, "x.m4b"), To: place(model.RootLibrary, "x.m4b"), After: tags}
	if err := apply.New(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}

	to := filepath.Join(folders[model.RootLibrary], "x.m4b")
	if before, after := chapters(t, from), chapters(t, to); after != before {
		t.Errorf("%q\n%q", before, after)
	}
	got, err := scan.Tags(to)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range tags {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
}

// An m4b that names another series in any of the ways audiobookshelf reads
// one has none of them after a book without a series.
func TestOldSeriesGoes(t *testing.T) {
	folders := testkit.Folders(t)
	olds := []string{"SERIES", "SERIES-PART", "TVSHOW", "TVEPISODEID", "GROUPING", "MVNM", "MVIN", "PART"}
	old := model.Tags{"MOOD": {"mine"}}
	for _, name := range olds {
		old[name] = []string{"Old " + name}
	}
	from, to := place(model.RootInbox, "x.m4b"), place(model.RootLibrary, "x.m4b")
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], from.Rel), old)
	if there, err := scan.Tags(filepath.Join(folders[model.RootInbox], from.Rel)); err != nil || len(there) != len(old) {
		t.Fatalf("before: %v %v", there, err)
	}

	step := model.Step{Kind: model.StepCopy, From: from, To: to, After: plan.BookTags(model.Book{Title: "Sea"})}
	if err := apply.New(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folders[model.RootLibrary], to.Rel)
	got, err := scan.Tags(path)
	if err != nil || len(got["MOOD"]) != 1 {
		t.Errorf("after: %v %v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range olds {
		if _, there := got[name]; there || strings.Contains(string(data), "Old "+name) {
			t.Errorf("%s is still there", name)
		}
	}
}

// Of the tags of another program only those go that have the name of one that
// is written or removed. The sound and the chapters stay, and the preview
// agrees. A writer that is not told to leaves them all, as for the music.
func TestDropTwins(t *testing.T) {
	const ext = "x.m4b"
	tags := model.Tags{"PART": nil, "SERIES": {"New"}, "TITLE": {"Sea"}}
	all := []string{"PART", "SERIES", "TITLE", "MOOD"}
	for name, c := range map[string]struct {
		set  func(*apply.Writer)
		stay []string
	}{
		"books": {(*apply.Writer).DropTwins, []string{"MOOD"}},
		"music": {func(*apply.Writer) {}, all},
	} {
		folders := testkit.Folders(t)
		from, to := filepath.Join(folders[model.RootInbox], ext), filepath.Join(folders[model.RootLibrary], ext)
		data := toneFile(t, from)

		writer := apply.New(folders, apply.Writable)
		c.set(writer)
		if err := writer.Fits(place(model.RootInbox, ext), tags); err != nil {
			t.Errorf("%s: fits: %v", name, err)
		}
		if err := writer.Do(model.Step{Kind: model.StepCopy, From: place(model.RootInbox, ext), To: place(model.RootLibrary, ext), After: tags}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if now, err := os.ReadFile(from); err != nil || !bytes.Equal(now, data) {
			t.Errorf("%s: the original changed: %v", name, err)
		}

		written, err := os.ReadFile(to)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range all {
			item := append([]byte(testkit.ToneSpace), "\x00\x00\x00"...)
			there := bytes.Contains(bytes.ToUpper(written), append(bytes.ToUpper(item), toneName(tag)...))
			if there != slices.Contains(c.stay, tag) {
				t.Errorf("%s: %s of tone is there: %v", name, tag, there)
			}
		}
		if chapters(t, from) != chapters(t, to) {
			t.Errorf("%s: other chapters", name)
		}
		before, err := audio.Sum(from)
		after, err2 := audio.Sum(to)
		if err != nil || err2 != nil || before != after {
			t.Errorf("%s: other sound: %v %v", name, err, err2)
		}
	}
}

// toneFile writes an m4b with the tags "Part", SERIES, TITLE and MOOD of tone.
func toneFile(t *testing.T, path string) []byte {
	t.Helper()
	testkit.Audio(t, path, model.Tags{"PART": {"old"}, "SERIES": {"old"}, "TITLX": {"old"}, "MOOD": {"old"}})
	for _, tag := range []string{"PART", "SERIES", "TITLX", "MOOD"} {
		testkit.Foreign(t, path, tag)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// TagLib keeps a title elsewhere, so another name becomes it; and
	// ffprobe finds "Part" as well.
	data = bytes.Replace(bytes.Replace(data, []byte("TITLX"), []byte("TITLE"), 1), []byte("PART"), []byte("Part"), 1)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

// toneName is the box "name" of an item, in capitals, behind the namespace:
// the size ends in a byte of its own.
func toneName(tag string) string {
	const head = 12 // size, "name", version
	return string(rune(head+len(tag))) + "NAME\x00\x00\x00\x00" + tag
}

// Of the folder of joined books a step only copies: nothing is written, moved
// or removed there, nor cleared up. Missing, it stops no other step.
func TestWorkOnlyRead(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootWork] = filepath.Join(t.TempDir(), "work")
	w := apply.New(folders, apply.Writable)
	joined := place(model.RootWork, "7/x.m4b")
	in := model.Step{Kind: model.StepCopy, From: joined, To: place(model.RootLibrary, "X/x.m4b")}

	if status, err := w.Status(in); status != apply.Lost || err != nil {
		t.Errorf("missing: %q %v", status, err)
	}
	unlock, err := w.Lock()
	if err != nil {
		t.Fatalf("missing: %v", err)
	}
	unlock()

	testkit.Audio(t, filepath.Join(folders[model.RootWork], joined.Rel), model.Tags{"TITLE": {"One"}})
	half := filepath.Join(folders[model.RootWork], "7", model.OwnPrefix+"x.m4b")
	if err := os.WriteFile(half, []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "y.m4b"), model.Tags{"TITLE": {"One"}})
	before := testkit.Tree(t, folders[model.RootWork])
	for name, step := range map[string]model.Step{
		"move out":  {Kind: model.StepMove, From: joined, To: place(model.RootTrash, "x.m4b")},
		"move in":   {Kind: model.StepMove, From: place(model.RootInbox, "y.m4b"), To: place(model.RootWork, "y.m4b")},
		"copy in":   {Kind: model.StepCopy, From: place(model.RootInbox, "y.m4b"), To: place(model.RootWork, "y.m4b")},
		"copy here": {Kind: model.StepCopy, From: joined, To: place(model.RootWork, "7/y.m4b")},
		"write":     {Kind: model.StepWrite, From: joined, To: joined, FromSum: model.ContentSum("x"), Content: "x"},
	} {
		if err := w.Do(step); err == nil {
			t.Errorf("%s: done", name)
		}
		if err := w.Clean(step); err == nil {
			t.Errorf("%s: cleaned", name)
		}
	}
	if err := errors.Join(w.Do(in), w.Clean(in)); err != nil {
		t.Errorf("copy out: %v", err)
	}
	if after := testkit.Tree(t, folders[model.RootWork]); !maps.Equal(before, after) {
		t.Errorf("work folder: %v", after)
	}
}

// The inbox folder of a library of books stays when its last book left; one
// of the music goes.
func TestBookLaneStays(t *testing.T) {
	folders := testkit.Folders(t)
	w := apply.New(folders, apply.Writable)
	// The settings may write "ö" as one sign where the disk has two.
	w.KeepLanes([]string{"auto/Audiobooks", "auto/H\u00f6rb\u00fccher"})
	const mac = "auto/Ho\u0308rbu\u0308cher"
	for from, left := range map[string]string{"auto/Audiobooks/Fog/CD1/1.mp3": "auto/Audiobooks", mac + "/Fog/1.mp3": mac, "auto/Other/Fog/1.mp3": "auto"} {
		abs := filepath.Join(folders[model.RootInbox], from)
		testkit.Audio(t, abs, nil)
		sum, err := w.Sum(place(model.RootInbox, from))
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Do(model.Step{Kind: model.StepMove, From: place(model.RootInbox, from), To: place(model.RootTrash, from), FromSum: sum}); err != nil {
			t.Fatal(err)
		}
		below, err := os.ReadDir(filepath.Join(folders[model.RootInbox], left))
		if err != nil || slices.ContainsFunc(below, func(e os.DirEntry) bool { return e.Name() == "Fog" || e.Name() == "Other" }) {
			t.Errorf("after %s: %v, %v", from, below, err)
		}
	}
}

// A tag of tone that cannot go is named in the refusal as tone calls it: one
// in a second list, which TagLib does not see, and one with a size of 64 bits.
func TestStuckTwins(t *testing.T) {
	const ext = "x.m4b"
	path := []string{"moov", "udta", "meta", "ilst"}
	for name, change := range map[string]func(data []byte, item, size int) []byte{
		"second list": func(data []byte, item, size int) []byte {
			list := bytes.LastIndex(data, []byte("ilst")) - 4
			second := binary.BigEndian.AppendUint32(nil, uint32(size+8))
			second = append(append(second, "ilst"...), data[item:item+size]...)
			end := list + int(binary.BigEndian.Uint32(data[list:]))
			return grown(slices.Insert(data, end, second...), len(second), path[:3])
		},
		"64 bits": func(data []byte, item, size int) []byte {
			binary.BigEndian.PutUint32(data[item:], 1)
			long := binary.BigEndian.AppendUint64(nil, uint64(size+8))
			return grown(slices.Insert(data, item+8, long...), len(long), path)
		},
	} {
		folders := testkit.Folders(t)
		from := filepath.Join(folders[model.RootInbox], ext)
		testkit.Audio(t, from, model.Tags{"PART": {"old"}, "MOOD": {"mine"}})
		testkit.Foreign(t, from, "PART")
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		item := bytes.LastIndex(data[:bytes.Index(data, []byte(testkit.ToneSpace))], []byte("----")) - 4
		data = change(data, item, int(binary.BigEndian.Uint32(data[item:])))
		if err := os.WriteFile(from, data, 0o644); err != nil {
			t.Fatal(err)
		}

		writer := apply.New(folders, apply.Writable)
		writer.DropTwins()
		err = writer.Do(model.Step{Kind: model.StepCopy, From: place(model.RootInbox, ext), To: place(model.RootLibrary, ext), After: model.Tags{"PART": {"2"}}})
		if err == nil || !strings.HasSuffix(err.Error(), `"----:com.pilabor.tone:PART"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// grown adds to the sizes of these boxes, each the last of its name.
func grown(data []byte, more int, boxes []string) []byte {
	for _, kind := range boxes {
		size := data[bytes.LastIndex(data, []byte(kind))-4:]
		binary.BigEndian.PutUint32(size, binary.BigEndian.Uint32(size)+uint32(more))
	}
	return data
}
