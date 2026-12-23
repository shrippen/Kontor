package apply_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

func place(root model.Root, rel string) model.Place { return model.Place{Root: root, Rel: rel} }

func copyStep() model.Step {
	return model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "a/track 1.flac"), To: place(model.RootLibrary, "X/Y/1.flac"),
		After: model.Tags{"TITLE": {"new"}}}
}

func TestReadOnlyWritesNothing(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	base := filepath.Dir(folders[model.RootInbox])
	before := testkit.Tree(t, base)

	w := apply.New(folders, apply.ReadOnly)
	if err := w.Do(copyStep()); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("do: %v", err)
	}
	if _, err := w.Lock(); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("lock: %v", err)
	}
	if after := testkit.Tree(t, base); !maps.Equal(before, after) {
		t.Error("files changed")
	}
}

func TestNeverOverwrites(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	there := filepath.Join(folders[model.RootLibrary], "X/Y/1.flac")
	testkit.Audio(t, there, model.Tags{"TITLE": {"mine"}})
	before := testkit.Tree(t, filepath.Dir(there))[there]

	w := apply.New(folders, apply.Writable)
	for _, kind := range []model.StepKind{model.StepCopy, model.StepMove} {
		step := copyStep()
		step.Kind = kind
		if err := w.Do(step); !errors.Is(err, apply.ErrExists) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if after := testkit.Tree(t, filepath.Dir(there))[there]; after != before {
		t.Error("the file there changed")
	}
}

func TestStaysInside(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	if err := os.Symlink(t.TempDir(), filepath.Join(folders[model.RootLibrary], "link")); err != nil {
		t.Fatal(err)
	}

	w := apply.New(folders, apply.Writable)
	for _, rel := range []string{"../out.flac", "/etc/out.flac", "link/out.flac", "link/new/out.flac"} {
		step := copyStep()
		step.To.Rel = rel
		if err := w.Do(step); !errors.Is(err, files.ErrOutside) {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

// wma cannot hold every tag. Such a file is refused, not filed half tagged.
const wma = ".wma"

// Every format must give back exactly what was written, also several values
// and names only Kontor uses.
func TestTagsInEveryFormat(t *testing.T) {
	after := model.Tags{"TITLE": {"Ünï 曲"}, "ARTISTS": {"One", "Two"}, "TRACKNUMBER": {"3"}, "TRACKTOTAL": {"12"}, "DISCNUMBER": {"2"},
		"DATE": {"2018-05-04"}, "COMPILATION": {"1"}, "MUSICBRAINZ_ALBUMID": {"id"}, "RELEASECOUNTRY": {"JP"},
		"RELEASETYPE": {"album", "soundtrack"}, "MUSICBRAINZ_ALBUMCOMMENT": {"c"}, "COMMENT": nil,
		"DISCOGS_ALBUMID": {"1"}, "BANDCAMP_ALBUM_ID": {"https://a.bandcamp.com/album/b"}, "SPOTIFY_ALBUM_ID": {"0aBcDeFgHiJkLmNoPqRsT1"},
		"DEEZER_ALBUM_ID": {"2"}, "BEATPORT_ALBUM_ID": {"3"}, "TIDAL_ALBUM_ID": {"4"},
		model.TagTrackGain: {"-9.46 dB"}, model.TagTrackPeak: {"0.902080"}, model.TagAlbumGain: {"0.00 dB"}, model.TagAlbumPeak: {"1.000000"},
		model.TagTrackGainR128: {"-3702"}, model.TagAlbumGainR128: {"12"}}

	for _, ext := range testkit.Formats {
		folders := testkit.Folders(t)
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], "x"+ext), model.Tags{"TITLE": {"old"}, "COMMENT": {"gone"}, "OWN": {"stays"}})

		to := filepath.Join(folders[model.RootLibrary], "x"+ext)
		step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext), After: after}
		w := apply.New(folders, apply.Writable)
		err := w.Do(step)
		if ext == wma {
			if _, statErr := os.Stat(to); !errors.Is(err, apply.ErrVerify) || statErr == nil {
				t.Errorf("%s: %v", ext, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if status, err := w.Status(step); status != apply.After || err != nil {
			t.Errorf("%s: %s %v", ext, status, err)
		}
		got, err := scan.Tags(to)
		if err != nil || (ext != ".m4a" && !reflect.DeepEqual(got["OWN"], []string{"stays"})) {
			t.Errorf("%s: own tag lost: %v %v", ext, got, err)
		}
	}
}

// TagLib turns "title" into "TITLE": not what was asked for, so nothing may
// land.
func TestWrongTagsNeverLand(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	step := copyStep()
	step.After = model.Tags{"title": {"new"}}
	if err := apply.New(folders, apply.Writable).Do(step); !errors.Is(err, apply.ErrVerify) {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "X/Y/1.flac")); err == nil {
		t.Error("the file is there")
	}
}

// The chapters of an audiobook are the same after tags of any size.
func TestChaptersStay(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "x.m4b"), model.Tags{"TITLE": {"old"}})
	to := filepath.Join(folders[model.RootLibrary], "x.m4b")
	step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x.m4b"), To: place(model.RootLibrary, "x.m4b"),
		After: model.Tags{"TITLE": {"Book"}, "DESCRIPTION": {strings.Repeat("la ", 50_000)}}}
	if err := apply.New(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}

	before := chapters(t, filepath.Join(folders[model.RootInbox], "x.m4b"))
	if after := chapters(t, to); after != before || !strings.Contains(before, "Zwei Ü") {
		t.Errorf("%q\n%q", before, after)
	}
}

// Nor do the tags of a book alter them, and all come back as audiobookshelf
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

// chapters returns the two lists of chapters in an MP4: the box "chpl", and
// the titles the track of text points to.
func chapters(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const lengths, offsets = 4, 8 // of the size before a name, of the name and the count behind it
	at := bytes.Index(data, []byte("chpl"))
	if at < lengths {
		t.Fatal("no list of chapters")
	}
	out := string(data[at : at+int(binary.BigEndian.Uint32(data[at-lengths:]))-lengths])

	last := bytes.LastIndex(data, []byte("stco")) // the text is the last track
	if last < 0 {
		t.Fatal("no track")
	}
	table := data[last+len("stco")+offsets:]
	for i := range binary.BigEndian.Uint32(data[last+offsets:]) {
		text := data[binary.BigEndian.Uint32(table[4*i:]):]
		out += "|" + string(text[2:2+binary.BigEndian.Uint16(text)])
	}
	return out
}

const limitEnv = "KONTOR_TEST_LIMIT"

// The disk fills up while TagLib makes room for the tags. It does not say
// so and the tags read back fine, but the sound is cut short. A limit on
// the file size gives the same failed write; it counts for the whole
// process, so the test calls itself.
func TestFullDiskIsNoticed(t *testing.T) {
	if ext := os.Getenv(limitEnv); ext != "" {
		writeWithLimit(t, ext)
		return
	}
	for _, ext := range testkit.Formats {
		cmd := exec.Command(os.Args[0], "-test.run=TestFullDiskIsNoticed")
		cmd.Env = append(os.Environ(), limitEnv+"="+ext)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", ext, err, out)
		}
	}
}

func writeWithLimit(t *testing.T, ext string) {
	signal.Ignore(syscall.SIGXFSZ)
	folders := testkit.Folders(t)
	from := filepath.Join(folders[model.RootInbox], "x"+ext)
	testkit.Audio(t, from, model.Tags{"TITLE": {"old"}})
	info, err := os.Stat(from)
	if err != nil {
		t.Fatal(err)
	}

	tags := model.Tags{"LYRICS": {strings.Repeat("la ", 40_000)}}
	step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext), After: tags}
	limit := uint64(info.Size()) + uint64(len(tags["LYRICS"][0])) - 1000
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: limit, Max: limit}); err != nil {
		t.Fatal(err)
	}
	if err := apply.New(folders, apply.Writable).Do(step); err == nil {
		t.Error("a file cut short counts as done")
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "x"+ext)); err == nil {
		t.Error("the file is in the library")
	}
}

func TestLockChecksFolders(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootInbox] += "-gone"
	if _, err := apply.New(folders, apply.Writable).Lock(); !errors.Is(err, apply.ErrFolder) {
		t.Errorf("no inbox: %v", err)
	}

	// Undo needs a rename from the library to the trash.
	other, err := os.MkdirTemp("/dev/shm", "kontor-test-")
	if err != nil {
		t.Skip("no second file system")
	}
	defer os.RemoveAll(other)
	folders = testkit.Folders(t)
	folders[model.RootTrash] = other
	if _, err := apply.New(folders, apply.Writable).Lock(); !errors.Is(err, syscall.EXDEV) {
		t.Errorf("trash on another disk: %v", err)
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); len(got) != 1 {
		t.Errorf("the probe stays behind: %v", got)
	}
}

func TestStatus(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	w := apply.New(folders, apply.Writable)

	step := copyStep()
	sum, err := w.Sum(step.From)
	if err != nil {
		t.Fatal(err)
	}
	step.FromSum = sum
	expect := func(name string, want apply.Status) {
		t.Helper()
		if status, err := w.Status(step); status != want || err != nil {
			t.Errorf("%s: %s %v", name, status, err)
		}
	}

	expect("planned", apply.Before)
	step.FromSum = "other"
	expect("other source", apply.Lost)
	step.From.Rel = "a/none.flac"
	expect("no source", apply.Lost)

	step = copyStep()
	if err := w.Do(step); err != nil {
		t.Fatal(err)
	}
	expect("done, hash not logged", apply.After)
	step.ToSum = "other"
	expect("changed since", apply.Foreign)

	// The right tags, but another sound: not from this step.
	step.ToSum = ""
	to := filepath.Join(folders[model.RootLibrary], step.To.Rel)
	data, err := os.ReadFile(to)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 0xff
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
	expect("other sound", apply.Foreign)

	// Only people may come apart at a comma.
	step.After = model.Tags{"ALBUM": {"One, Two"}}
	if err := os.Remove(to); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, to, model.Tags{"ALBUM": {"One", "Two"}})
	expect("comma in an album", apply.Foreign)

	// A move with both ends there has not happened, and must not.
	move := model.Step{Kind: model.StepMove, From: step.To, To: copyStep().From}
	if move.FromSum, err = w.Sum(move.To); err != nil {
		t.Fatal(err)
	}
	step = move
	expect("both ends", apply.Foreign)

	// Another file in the place the move took its file from: a new file
	// where a replaced one lay. The move is done, if the log says so.
	if err := os.WriteFile(to, []byte("new file"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("another file at the source, not logged", apply.Foreign)
	step.ToSum = step.FromSum
	expect("another file at the source", apply.After)
}

// credits is an ID3v2.4 tag with one list of roles and people.
func credits(frame string, list ...string) []byte {
	text := append([]byte{3}, strings.Join(list, "\x00")...)
	size := func(n int) []byte { return []byte{0, 0, byte(n >> 7), byte(n & 0x7f)} }
	body := slices.Concat([]byte(frame), size(len(text)), []byte{0, 0}, text)
	return slices.Concat([]byte{'I', 'D', '3', 4, 0, 0}, size(len(body)), body)
}

// withCredits writes a file that has nothing but this tag.
func withCredits(t *testing.T, path string, tag []byte) {
	t.Helper()
	testkit.Audio(t, path, nil)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(path) == ".wav" {
		if len(tag)%2 == 1 {
			tag = append(tag, 0)
		}
		data = append(data, 'I', 'D', '3', ' ', byte(len(tag)), byte(len(tag)>>8), 0, 0)
		data = append(data, tag...)
		binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	} else {
		data = append(tag, data...)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TagLib drops the whole list of people if it does not know one of the
// roles, and does not say so.
func TestPeopleStay(t *testing.T) {
	for _, ext := range []string{".mp3", ".wav"} {
		for _, c := range []struct {
			name string
			tag  []byte
			want error
		}{
			{"known roles", credits("TIPL", "producer", "Bob", "mix", "Al"), nil},
			{"unknown role", credits("TIPL", "producer", "Bob", "mastering", "Al"), apply.ErrPeople},
			{"players", credits("TMCL", "guitar", "Bob"), nil},
		} {
			folders := testkit.Folders(t)
			withCredits(t, filepath.Join(folders[model.RootInbox], "x"+ext), c.tag)
			to := place(model.RootLibrary, "x"+ext)
			step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: to, After: model.Tags{"TITLE": {"new"}}}

			if err := apply.New(folders, apply.Writable).Do(step); !errors.Is(err, c.want) {
				t.Errorf("%s %s: %v", ext, c.name, err)
			}
			if _, err := os.Stat(filepath.Join(folders[to.Root], to.Rel)); (err == nil) != (c.want == nil) {
				t.Errorf("%s %s: in the library: %v", ext, c.name, err == nil)
			}
		}
	}
}

// Every tag TagLib keeps under a name of its own in M4A can be written, and
// stays when another is written.
func TestKnownTagsM4A(t *testing.T) {
	const keys = "TITLE ARTIST ALBUM COMMENT GENRE DATE COMPOSER GROUPING ALBUMARTIST COPYRIGHT LYRICS ENCODING ENCODEDBY " +
		"ALBUMSORT ALBUMARTISTSORT ARTISTSORT TITLESORT COMPOSERSORT SHOWSORT WORK MOVEMENTNAME OWNER " +
		"PODCASTCATEGORY PODCASTDESC PODCASTID PODCASTURL TVEPISODEID TVNETWORK TVSHOW " +
		"MUSICBRAINZ_TRACKID MUSICBRAINZ_ARTISTID MUSICBRAINZ_ALBUMID MUSICBRAINZ_ALBUMARTISTID MUSICBRAINZ_RELEASEGROUPID " +
		"MUSICBRAINZ_RELEASETRACKID MUSICBRAINZ_WORKID RELEASECOUNTRY RELEASESTATUS RELEASETYPE ARTISTS ORIGINALDATE ISRC LABEL"
	const numbers = "TRACKNUMBER DISCNUMBER BPM COMPILATION SHOWWORKMOVEMENT GAPLESSPLAYBACK PODCAST TVEPISODE TVSEASON MOVEMENTNUMBER MOVEMENTCOUNT"
	all := model.Tags{}
	for name := range strings.FieldsSeq(keys) {
		all[name] = []string{"x"}
	}
	for name := range strings.FieldsSeq(numbers) {
		all[name] = []string{"1"}
	}

	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "x.m4a"), model.Tags{})
	do := apply.New(folders, apply.Writable)
	for i, tags := range []model.Tags{all, {"GENRE": {"Folk"}}, {"GENRE": {}, "BPM": {"300"}}} {
		from := place(model.RootLibrary, fmt.Sprintf("%d.m4a", i-1))
		if i == 0 {
			from = place(model.RootInbox, "x.m4a")
		}
		step := model.Step{Kind: model.StepCopy, From: from, To: place(model.RootLibrary, fmt.Sprintf("%d.m4a", i)), After: tags}
		if err := do.Do(step); err != nil {
			t.Errorf("%d: %v", i, err)
		}
	}
	if err := do.Fits(place(model.RootLibrary, "1.m4a"), model.Tags{"MOOD": {"calm"}}); err != nil {
		t.Error(err)
	}
}

// ID3 keeps several producers as one text with commas.
func TestSeveralProducers(t *testing.T) {
	for _, ext := range testkit.Formats {
		if ext == wma {
			continue
		}
		folders := testkit.Folders(t)
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], "x"+ext), nil)
		step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext),
			After: model.Tags{"PRODUCER": {"Bob, Al"}, "ENGINEER": {"Cy", "Di"}}}
		w := apply.New(folders, apply.Writable)
		if err := w.Do(step); err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if status, err := w.Status(step); status != apply.After || err != nil {
			t.Errorf("%s: %s %v", ext, status, err)
		}
	}
}

// The artist's folder is a link the owner made: it stays.
func TestLinksStay(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	library := folders[model.RootLibrary]
	if err := errors.Join(os.Mkdir(filepath.Join(library, "Real"), 0o755), os.Symlink("Real", filepath.Join(library, "X"))); err != nil {
		t.Fatal(err)
	}

	w, step := apply.New(folders, apply.Writable), copyStep()
	if err := w.Do(step); err != nil {
		t.Fatal(err)
	}
	if err := w.Do(model.Step{Kind: model.StepMove, From: step.To, To: place(model.RootTrash, "1.flac")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(library, "X")); err != nil {
		t.Error("the link is gone")
	}
	if _, err := os.Stat(filepath.Join(library, "Real", "Y")); err == nil {
		t.Error("the empty album folder stays")
	}
}

// The last file leaves an album of the inbox: the album folder goes, its
// lane stays, as the watch does not see one made again.
func TestLaneStays(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "preview/a", ".flac", 1)
	inbox := folders[model.RootInbox]

	w := apply.New(folders, apply.Writable)
	for _, name := range []string{"track 1.flac", "cover.jpg"} {
		step := model.Step{Kind: model.StepMove, From: place(model.RootInbox, "preview/a/"+name), To: place(model.RootTrash, "x/"+name)}
		if err := w.Do(step); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(inbox, "preview", "a")); err == nil {
		t.Error("the empty album folder stays")
	}
	if _, err := os.Stat(filepath.Join(inbox, "preview")); err != nil {
		t.Errorf("the lane is gone: %v", err)
	}
}

// Who waits for the lock says so once: kontor apply beside a long scan
// would look stuck.
func TestLockSaysItWaits(t *testing.T) {
	folders := testkit.Folders(t)
	first, second := apply.New(folders, apply.Writable), apply.New(folders, apply.Writable)
	unlock, err := first.Lock()
	if err != nil {
		t.Fatal(err)
	}

	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)

	got := make(chan error, 1)
	go func() {
		unlock2, err := second.Lock()
		if err == nil {
			unlock2()
		}
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	unlock()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "waits") {
		t.Errorf("log: %q", log.String())
	}
}

func writeStep(content string) model.Step {
	to := place(model.RootLibrary, "X/Y/1.lrc")
	return model.Step{Kind: model.StepWrite, From: to, To: to, FromSum: model.ContentSum(content), Content: content}
}

func TestWriteStatus(t *testing.T) {
	folders := testkit.Folders(t)
	w := apply.New(folders, apply.Writable)
	step := writeStep("[00:01.00]hi")
	to := filepath.Join(folders[model.RootLibrary], step.To.Rel)

	expect := func(name string, want apply.Status) {
		t.Helper()
		if status, err := w.Status(step); status != want || err != nil {
			t.Errorf("%s: %s %v", name, status, err)
		}
	}
	expect("planned", apply.Before)

	if err := w.Do(step); err != nil {
		t.Fatal(err)
	}
	expect("done", apply.After)

	if err := os.WriteFile(to, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("other content", apply.Foreign)
}

// A step that lost its content (read to be shown) writes nothing.
func TestWriteWithoutContent(t *testing.T) {
	folders := testkit.Folders(t)
	step := writeStep("[00:01.00]hi")
	step.Content = ""
	if err := apply.New(folders, apply.Writable).Do(step); err == nil {
		t.Error("written")
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], step.To.Rel)); err == nil {
		t.Error("a file is there")
	}
}

func TestWriteContent(t *testing.T) {
	folders := testkit.Folders(t)
	w := apply.New(folders, apply.Writable)
	step := writeStep("[00:01.00]hi\n")
	if err := w.Do(step); err != nil {
		t.Fatal(err)
	}

	to := filepath.Join(folders[model.RootLibrary], step.To.Rel)
	if got, err := os.ReadFile(to); err != nil || string(got) != step.Content {
		t.Errorf("content %q %v", got, err)
	}
	if sum, err := w.Sum(step.To); err != nil || sum != step.FromSum {
		t.Errorf("sum %q %v", sum, err)
	}
	if tree := testkit.Tree(t, filepath.Dir(to)); len(tree) != 2 {
		t.Errorf("a temporary file is left (folder and file expected): %v", tree)
	}
}

func TestWriteNeverOverwrites(t *testing.T) {
	folders := testkit.Folders(t)
	step := writeStep("new")
	to := filepath.Join(folders[model.RootLibrary], step.To.Rel)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	w := apply.New(folders, apply.Writable)
	if err := w.Do(step); !errors.Is(err, apply.ErrExists) {
		t.Errorf("do: %v", err)
	}
	if got, err := os.ReadFile(to); err != nil || string(got) != "mine" {
		t.Errorf("the file there changed: %q %v", got, err)
	}

	// Cleaning up leaves the file there (folder and file).
	if err := w.Clean(step); err != nil {
		t.Fatal(err)
	}
	if tree := testkit.Tree(t, filepath.Dir(to)); len(tree) != 2 {
		t.Errorf("after clean: %v", tree)
	}
}

func TestWriteReadOnlyAndInside(t *testing.T) {
	folders := testkit.Folders(t)
	base := filepath.Dir(folders[model.RootLibrary])
	before := testkit.Tree(t, base)

	if err := apply.New(folders, apply.ReadOnly).Do(writeStep("x")); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}
	if after := testkit.Tree(t, base); !maps.Equal(before, after) {
		t.Error("files changed")
	}

	w := apply.New(folders, apply.Writable)
	for _, rel := range []string{"../out.lrc", "/etc/out.lrc"} {
		step := writeStep("x")
		step.From.Rel, step.To.Rel = rel, rel
		if err := w.Do(step); !errors.Is(err, files.ErrOutside) {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

// imagesIn counts the pictures embedded in a file.
func imagesIn(t *testing.T, path string) int {
	t.Helper()
	props, err := taglib.ReadProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	return len(props.Images)
}

// A copy that drops the pictures has none left, however many there were;
// the source keeps them, the tags and the sound are as asked (E-18).
func TestDropImages(t *testing.T) {
	for _, ext := range testkit.Formats {
		if ext == wma {
			continue
		}
		for _, after := range []model.Tags{nil, {"COMMENT": nil, "TITLE": {"new"}}} {
			folders := testkit.Folders(t)
			from := filepath.Join(folders[model.RootInbox], "x"+ext)
			testkit.Audio(t, from, model.Tags{"TITLE": {"old"}, "COMMENT": {"gone"}, "OWN": {"stays"}})
			testkit.Pictures(t, from, 2)
			if got := imagesIn(t, from); got != 2 {
				t.Fatalf("%s: sample has %d pictures", ext, got)
			}

			step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext),
				After: after, Images: model.ImagesDrop}
			w := apply.New(folders, apply.Writable)
			if err := w.Do(step); err != nil {
				t.Fatalf("%s: %v", ext, err)
			}

			to := filepath.Join(folders[model.RootLibrary], "x"+ext)
			if got := imagesIn(t, to); got != 0 {
				t.Errorf("%s: %d pictures left in the copy", ext, got)
			}
			if got := imagesIn(t, from); got != 2 {
				t.Errorf("%s: the source has %d pictures", ext, got)
			}
			tags, err := scan.Tags(to)
			if err != nil || tags["OWN"] == nil {
				t.Errorf("%s: tags %v %v", ext, tags, err)
			}
			if len(after) > 0 && (tags["COMMENT"] != nil || tags["TITLE"][0] != "new") {
				t.Errorf("%s: tags %v", ext, tags)
			}
			if status, err := w.Status(step); status != apply.After || err != nil {
				t.Errorf("%s: status %s %v", ext, status, err)
			}
		}
	}
}

// Without the order to drop them the pictures stay. After a crash a copy
// that still has them is not the result of a step that drops them.
func TestKeepImages(t *testing.T) {
	folders := testkit.Folders(t)
	from := filepath.Join(folders[model.RootInbox], "x.flac")
	testkit.Audio(t, from, model.Tags{"TITLE": {"old"}})
	testkit.Pictures(t, from, 2)

	step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x.flac"), To: place(model.RootLibrary, "x.flac")}
	w := apply.New(folders, apply.Writable)
	if err := w.Do(step); err != nil {
		t.Fatal(err)
	}
	if got := imagesIn(t, filepath.Join(folders[model.RootLibrary], "x.flac")); got != 2 {
		t.Errorf("%d pictures in the copy, want 2", got)
	}

	step.Images = model.ImagesDrop
	if status, err := w.Status(step); status != apply.Foreign || err != nil {
		t.Errorf("status %s %v, want foreign", status, err)
	}
}

// As many pictures as the limit allows are still taken out; the error of
// more names the target, not the temporary file.
func TestDropManyImages(t *testing.T) {
	for _, c := range []struct {
		count int
		fails bool
	}{{64, false}, {65, true}} {
		folders := testkit.Folders(t)
		from := filepath.Join(folders[model.RootInbox], "x.flac")
		testkit.Audio(t, from, model.Tags{"TITLE": {"old"}})
		testkit.Pictures(t, from, c.count)

		step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x.flac"), To: place(model.RootLibrary, "x.flac"), Images: model.ImagesDrop}
		err := apply.New(folders, apply.Writable).Do(step)
		if c.fails != (err != nil) {
			t.Errorf("%d pictures: %v", c.count, err)
		}
		if err != nil && strings.Contains(err.Error(), ".kontor-") {
			t.Errorf("%d pictures: the error names the temporary file: %v", c.count, err)
		}
	}
}
