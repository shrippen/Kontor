package bookcare

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const editedFog = "Ann/Fog"

// shelved is a library with a book of these audio files, read, its queue of
// changes served.
func shelved(t *testing.T, files ...string) intake {
	t.Helper()
	w := newIntake(t)
	for _, name := range files {
		testkit.Audio(t, w.annPath("Fog/"+name), model.Tags{"TITLE": {name}, "ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "MOOD": {"mine"}})
	}
	write(t, w.annPath("Fog/desc.txt"), "Old.\n")
	w.rescan(t)
	serving(t, w.in.Fixes)
	return w
}

// wanted is what the page shows of the book, with these fields typed.
func (w intake) wanted(t *testing.T, typed books.Edits) Wanted {
	t.Helper()
	now, err := w.Editing(novels, editedFog)
	if err != nil {
		t.Fatal(err)
	}
	out := Wanted{Seen: now.Seen, Fields: maps.Clone(books.Edits(now.Fields))}
	maps.Copy(out.Fields, typed)
	return out
}

// previewed asks for the preview and returns the page once its job is over.
func (w intake) previewed(t *testing.T, want Wanted) Editing {
	t.Helper()
	if err := w.AskEdit(novels, editedFog, want); err != nil {
		t.Fatal(err)
	}
	return w.after(t)
}

func (w intake) after(t *testing.T) Editing {
	t.Helper()
	drained(t, w.in.Fixes)
	out, err := w.Editing(novels, editedFog)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w intake) written(t *testing.T, id int64) {
	t.Helper()
	if err := w.AskWrite(novels, editedFog, id); err != nil {
		t.Fatal(err)
	}
	if now := w.after(t); now.Failed != nil || now.Written != id || now.Planned != nil {
		t.Fatalf("%+v", now)
	}
}

func (w intake) tagsOf(t *testing.T, name string) model.Tags {
	t.Helper()
	tags, err := scan.Tags(w.annPath("Fog/" + name))
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

func jpegData(t *testing.T, shade byte) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	img.Pix[0] = shade
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// Fields and cover are one change; after the next scan the page shows them,
// and undo gives back the very files.
func TestEditBook(t *testing.T) {
	w := shelved(t, "a.m4b")
	before := testkit.Tree(t, w.library())

	want := w.wanted(t, books.Edits{books.FieldTitle: "Mist", books.FieldNarrators: "Bob", books.FieldAbout: "New.",
		books.FieldSubtitle: "A Tale", books.FieldPublisher: "Home"})
	want.Cover, want.Picture = CoverUploaded, jpegData(t, 1)
	now := w.previewed(t, want)
	if now.Failed != nil || now.Planned == nil || now.Planned.Kind != model.ChangeEdit {
		t.Fatalf("%+v", now)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Fatal("a preview wrote")
	}
	if cover, err := w.PreviewCover(novels, now.Planned.ID); err != nil || !bytes.Equal(cover, want.Picture) {
		t.Errorf("cover: %d bytes, %v", len(cover), err)
	}

	w.written(t, now.Planned.ID)
	w.saysMist(t, want.Picture)

	w.undone(t, 1)
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
	w.rescan(t)
	if now, err := w.Editing(novels, editedFog); err != nil || now.Written != 0 {
		t.Errorf("%+v %v", now, err)
	}
}

// saysMist makes sure files and, after a scan, the catalogue say what was
// asked for.
func (w intake) saysMist(t *testing.T, picture []byte) {
	t.Helper()
	tags := w.tagsOf(t, "a.m4b")
	for name, want := range map[string]string{"ALBUM": "Mist", "TITLE": "Mist", "SUBTITLE": "A Tale", "COMPOSER": "Bob",
		"PUBLISHER": "Home", "MOOD": "mine"} {
		if !slices.Equal(tags[name], []string{want}) {
			t.Errorf("%s = %q, want %q", name, tags[name], want)
		}
	}
	for name, content := range map[string]string{"desc.txt": "New.\n", "reader.txt": "Bob\n", "cover.jpg": string(picture)} {
		if got, err := os.ReadFile(w.annPath("Fog/" + name)); err != nil || string(got) != content {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}

	w.rescan(t)
	got := book(t, w.Service, editedFog)
	if got.Title != "Mist" || got.Description != "New." || !slices.Equal(got.Narrators, []string{"Bob"}) || got.Color == "" ||
		got.Subtitle != "A Tale" || got.Publisher != "Home" {
		t.Errorf("catalogue: %+v", got)
	}
}

// Of a book of several files each keeps the name of its chapter.
func TestEditBookOfFiles(t *testing.T) {
	w := shelved(t, "1.mp3", "2.mp3")
	now := w.previewed(t, w.wanted(t, books.Edits{books.FieldTitle: "Mist", books.FieldYear: "2001"}))
	if now.Failed != nil || now.Planned == nil {
		t.Fatalf("%+v", now)
	}
	w.written(t, now.Planned.ID)
	for _, name := range []string{"1.mp3", "2.mp3"} {
		tags := w.tagsOf(t, name)
		if tags["ALBUM"][0] != "Mist" || tags["TITLE"][0] != name || tags["DATE"][0] != "2001" {
			t.Errorf("%s: %v", name, tags)
		}
	}
}

// The chapters of an m4b and its sound stay as they were.
func TestEditBookKeepsChapters(t *testing.T) {
	client, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	w := newIntake(t)
	meta := filepath.Join(t.TempDir(), "meta")
	write(t, meta, ";FFMETADATA1\nalbum=Fog\nartist=Ann\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=500\ntitle=One\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=500\nEND=1000\ntitle=Two\n")
	file := w.annPath("Fog/a.m4b")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	made := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc", "-i", meta, "-map_metadata", "1", "-map_chapters", "1",
		"-t", "1", "-c:a", "aac", file)
	if out, err := made.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	w.rescan(t)
	serving(t, w.in.Fixes)
	before, err := client.Chapters(t.Context(), file)
	if err != nil || len(before) != 2 {
		t.Fatal(before, err)
	}

	want := w.wanted(t, books.Edits{books.FieldTitle: "A much longer title than before", books.FieldSeries: "Weather", books.FieldPart: "2"})
	want.Cover, want.Picture = CoverUploaded, jpegData(t, 1)
	now := w.previewed(t, want)
	if now.Failed != nil || now.Planned == nil {
		t.Fatalf("%+v", now)
	}
	w.written(t, now.Planned.ID)
	if after, err := client.Chapters(t.Context(), file); err != nil || !slices.Equal(after, before) {
		t.Errorf("%v %v, want %v", after, err, before)
	}
}

// Nothing is planned that the owner has not seen, or that cannot be right.
func TestEditBookRefused(t *testing.T) {
	w := shelved(t, "a.m4b")
	before := testkit.Tree(t, w.library())

	want := w.wanted(t, nil)
	if now := w.previewed(t, want); !Unchanged(now.Failed) || now.Planned != nil {
		t.Errorf("nothing typed: %+v", now)
	}
	want.Cover, want.Picture = CoverUploaded, []byte("no picture")
	if now := w.previewed(t, want); !errors.Is(now.Failed, ErrPicture) {
		t.Errorf("no picture: %v", now.Failed)
	}
	if err := w.AskEdit(novels, editedFog, w.wanted(t, books.Edits{books.FieldTitle: ""})); !errors.Is(err, books.ErrDraft) {
		t.Errorf("no title: %v", err)
	}
	stale := w.wanted(t, books.Edits{books.FieldTitle: "Mist"})
	stale.Seen = "another"
	if err := w.AskEdit(novels, editedFog, stale); !errors.Is(err, books.ErrChanged) {
		t.Errorf("stale page: %v", err)
	}
	if err := w.AskWrite(novels, editedFog, 99); !errors.Is(err, books.ErrNoPlan) {
		t.Errorf("unseen preview: %v", err)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("written: %v", got)
	}

	// Changed on the disk, not yet in the catalogue.
	want = w.wanted(t, books.Edits{books.FieldTitle: "Mist"})
	write(t, w.annPath("Fog/desc.txt"), "Typed by hand meanwhile.\n")
	if now := w.previewed(t, want); !errors.Is(now.Failed, books.ErrChanged) || now.Planned != nil {
		t.Errorf("changed on disk: %+v", now)
	}
}

// Files that changed after the preview are not written over.
func TestEditBookChangedAfter(t *testing.T) {
	w := shelved(t, "a.m4b")
	now := w.previewed(t, w.wanted(t, books.Edits{books.FieldTitle: "Mist"}))
	write(t, w.annPath("Fog/a.m4b"), "another file")
	before := testkit.Tree(t, w.library())
	if err := w.AskWrite(novels, editedFog, now.Planned.ID); err != nil {
		t.Fatal(err)
	}
	if now := w.after(t); now.Failed == nil {
		t.Errorf("%+v", now)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
}

// A writing that failed does not hide the preview asked for after it.
func TestEditBookAfterFailedWrite(t *testing.T) {
	w := shelved(t, "a.m4b")
	now := w.previewed(t, w.wanted(t, books.Edits{books.FieldTitle: "Mist"}))
	testkit.Audio(t, w.annPath("Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	if err := w.AskWrite(novels, editedFog, now.Planned.ID); err != nil {
		t.Fatal(err)
	}
	if now := w.after(t); now.Failed == nil {
		t.Fatalf("%+v", now)
	}

	w.rescan(t)
	again := w.previewed(t, w.wanted(t, books.Edits{books.FieldTitle: "Mist"}))
	if again.Failed != nil || again.Planned == nil || again.Planned.ID == now.Planned.ID {
		t.Fatalf("%v %+v", again.Failed, again.Planned)
	}
}

// While read-only nothing is asked.
func TestEditBookReadOnly(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.annPath("Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	w.rescan(t)
	if err := w.AskEdit(novels, editedFog, w.wanted(t, books.Edits{books.FieldTitle: "Mist"})); !errors.Is(err, books.ErrReadOnly) {
		t.Error(err)
	}
}

// Preview and writing asked for before the program ended are done after it
// started.
func TestEditBookOutlivesRestart(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.annPath("Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	w.rescan(t)

	_, fixes := w.keeping(t)
	w.rescan(t)
	want := w.wanted(t, books.Edits{books.FieldTitle: "Mist"})
	want.Cover, want.Picture = CoverUploaded, jpegData(t, 1)
	unbegun(t, fixes, func() error { return w.AskEdit(novels, editedFog, want) })

	_, fixes = w.keeping(t)
	w.rescan(t)
	resumed(t, fixes)
	now, err := w.Editing(novels, editedFog)
	if err != nil || now.Planned == nil {
		t.Fatalf("%+v %v", now, err)
	}

	_, fixes = w.keeping(t)
	w.rescan(t)
	unbegun(t, fixes, func() error { return w.AskWrite(novels, editedFog, now.Planned.ID) })
	_, fixes = w.keeping(t)
	resumed(t, fixes)
	if tags := w.tagsOf(t, "a.m4b"); tags["ALBUM"][0] != "Mist" {
		t.Errorf("%v", tags)
	}
	if got, err := os.ReadFile(w.annPath("Fog/cover.jpg")); err != nil || !bytes.Equal(got, want.Picture) {
		t.Error("cover", err)
	}
	w.noJobs(t)
}

// shop is Audible with one cover.
type shop struct {
	books.Audnexus
	books.Covers
	picture []byte
}

func (s shop) Book(_ context.Context, asin, _ string) (model.Book, error) {
	return model.Book{ASIN: asin, Cover: "address"}, nil
}

func (s shop) Chapters(context.Context, string, string) ([]model.Chapter, time.Duration, error) {
	return nil, 0, nil
}

func (s shop) Amazon(context.Context, string) ([]byte, error) { return s.picture, nil }

// The cover of Audible goes by the ASIN in the form; a preview that takes the
// place of another keeps no picture of that one.
func TestEditBookShopCover(t *testing.T) {
	w := shelved(t, "a.m4b")
	audible := shop{picture: jpegData(t, 2)}
	queue := jobs.New()
	w.handIn(books.Inbox{Waiting: repos.NewWaitingBooks(w.db), Queue: jobs.New(), Fixes: queue, Looks: jobs.New(), Audnexus: audible, Covers: audible})
	serving(t, queue)

	want := w.wanted(t, nil)
	want.Cover = CoverShop
	if now := w.previewed(t, want); !errors.Is(now.Failed, books.ErrASIN) {
		t.Fatalf("no ASIN: %+v", now)
	}
	want.Fields[books.FieldASIN] = "B000000001"
	first := w.previewed(t, want)
	if first.Failed != nil || first.Planned == nil {
		t.Fatalf("%+v", first)
	}
	want.Fields[books.FieldTitle] = "Mist"
	second := w.previewed(t, want)
	if cover, err := w.PreviewCover(novels, second.Planned.ID); err != nil || !bytes.Equal(cover, audible.picture) {
		t.Errorf("cover: %d bytes, %v", len(cover), err)
	}
	var kept int
	if err := w.db.QueryRow("SELECT count(*) FROM contents WHERE change_id = ?", first.Planned.ID).Scan(&kept); err != nil || kept != 0 {
		t.Errorf("%d contents of the first preview, %v", kept, err)
	}
}
