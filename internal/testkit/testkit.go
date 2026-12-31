// Package testkit helps tests: sample albums, a picture of a folder tree,
// and a writer that fails on demand. Not part of the program.
package testkit

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

//go:embed testdata/silence.*
var samples embed.FS

// Formats are the audio formats there is a sample of: silence, in the m4b with two
// chapters.
var Formats = []string{".flac", ".mp3", ".m4a", ".m4b", ".opus", ".ogg", ".wma", ".wav", ".aiff"}

// Folders creates the three music folders in a temporary place.
func Folders(t *testing.T) files.Folders {
	t.Helper()
	base := t.TempDir()
	folders := files.Folders{}
	for _, root := range []model.Root{model.RootInbox, model.RootLibrary, model.RootTrash} {
		folders[root] = filepath.Join(base, string(root))
		check(t, os.Mkdir(folders[root], 0o755))
	}
	return folders
}

// tagged are the files Audio made, by format and tags: writing the tags takes far
// longer than the bytes, and the large tests want the same few again and again.
var tagged sync.Map

// Audio writes a silent file with these tags.
func Audio(t *testing.T, path string, tags model.Tags) {
	t.Helper()
	key := fmt.Sprintf("%s %q", filepath.Ext(path), tags)
	if made, ok := tagged.Load(key); ok {
		check(t, os.MkdirAll(filepath.Dir(path), 0o755))
		check(t, os.WriteFile(path, made.([]byte), 0o644))
		return
	}
	data, err := samples.ReadFile("testdata/silence" + filepath.Ext(path))
	check(t, err)
	check(t, os.MkdirAll(filepath.Dir(path), 0o755))
	check(t, os.WriteFile(path, data, 0o644))
	check(t, taglib.WriteTags(path, tags, taglib.Clear))
	data, err = os.ReadFile(path)
	check(t, err)
	tagged.Store(key, data)
}

// ToneSpace is the namespace the program tone keeps tags of an m4b in, as
// long as that of TagLib.
const ToneSpace = "com.pilabor.tone"

// Foreign gives a tag of an MP4 file, which TagLib wrote under its own name,
// to the namespace of tone.
func Foreign(t *testing.T, path, tag string) {
	t.Helper()
	const mean = "com.apple.iTunes"
	data, err := os.ReadFile(path)
	check(t, err)
	name := bytes.Index(data, []byte("name\x00\x00\x00\x00"+tag))
	if name < 0 {
		t.Fatalf("%s has no item %s", path, tag)
	}
	copy(data[bytes.LastIndex(data[:name], []byte(mean)):], ToneSpace)
	check(t, os.WriteFile(path, data, 0o644))
}

// Album writes an album of n tracks and a cover into the inbox.
func Album(t *testing.T, folders files.Folders, folder, ext string, n int) {
	t.Helper()
	dir := filepath.Join(folders[model.RootInbox], folder)
	for i := 1; i <= n; i++ {
		Audio(t, filepath.Join(dir, fmt.Sprintf("track %d%s", i, ext)), model.Tags{
			model.TagAlbum:       {"old album"},
			model.TagAlbumArtist: {"Old Artist"},
			model.TagArtist:      {"Old Artist"},
			model.TagTitle:       {fmt.Sprintf("old title %d", i)},
			model.TagTrack:       {fmt.Sprint(i)},
			model.TagDate:        {"1999"},
			"COMMENT":            {"keep me"},
		})
	}
	check(t, os.WriteFile(filepath.Join(dir, "cover.jpg"), Cover(t), 0o644))
}

// Cover is the content of the cover file of an Album: a small picture.
func Cover(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	check(t, jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, 2, 2)), nil))
	return out.Bytes()
}

// Pictures embeds n small different pictures into the file at path.
func Pictures(t *testing.T, path string, n int) {
	t.Helper()
	for i := range n {
		img := image.NewGray(image.Rect(0, 0, 2, 2))
		img.Pix[0] = byte(i + 1)
		var data bytes.Buffer
		check(t, png.Encode(&data, img))
		check(t, taglib.WriteImageOptions(path, data.Bytes(), i, "Front Cover", "", ""))
	}
}

// probe is the file a writer moves to the trash and removes, to see whether
// it can: a program that runs does so at any moment.
const probe = model.OwnPrefix + "probe"

// Grow makes an M4A or M4B size bytes larger, by a box that says
// nothing before the one with the tags. Its length has 64 bits, as that of the
// sound in a large file. It is a hole and takes no room on the disk.
func Grow(t *testing.T, path string, size int64) {
	t.Helper()
	data, err := os.ReadFile(path)
	check(t, err)
	moov := bytes.LastIndex(data, []byte("moov")) - 4 // its length comes first
	box := binary.BigEndian.AppendUint64([]byte("\x00\x00\x00\x01free"), uint64(size))

	file, err := os.Create(path)
	check(t, err)
	defer file.Close()
	_, err = file.Write(append(data[:moov:moov], box...))
	check(t, err)
	_, err = file.WriteAt(data[moov:], int64(moov)+size)
	check(t, err)
}

// Tree maps every file and folder below dir to a hash of its content. The
// marks of the library and the inbox are left out, and a probe that is on its way.
func Tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	check(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == scan.MarkName || entry.Name() == scan.InboxMarkName {
			return nil
		}
		if entry.IsDir() {
			out[path] = "folder"
			return nil
		}
		data, err := os.ReadFile(path)
		if entry.Name() == probe && (errors.Is(err, fs.ErrNotExist) || goes(path)) {
			return nil
		}
		out[path] = fmt.Sprintf("%x", sha256.Sum256(data))
		return err
	}))
	return out
}

// probeStays is how long a probe may take to be removed.
const probeStays = 5 * time.Second

// leftBehind says that a probe was waited for in vain: something is broken
// then, and no other one is waited for, or each tree of a failing test would.
var leftBehind atomic.Bool

// goes says whether a probe is removed soon; one that stays was left behind.
func goes(path string) bool {
	if leftBehind.Load() {
		return false
	}
	for end := time.Now().Add(probeStays); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	leftBehind.Store(true)
	return false
}

// ErrFail is what a failing writer reports.
var ErrFail = errors.New("writer fails on purpose")

// Crash is the panic value of a writer that dies.
const Crash = "writer dies on purpose"

// FailHow says what happens at the chosen step.
type FailHow int

const (
	FailError       FailHow = iota // the step returns an error and leaves half a file
	FailCrashBefore                // the program dies before the step
	FailCrashHalf                  // it dies while the new file is half written
	FailCrashAfter                 // it dies after the step, before the log knows
)

// Failing lets step number At (from 0) fail once. Steps that take back
// count on.
type Failing struct {
	*apply.Writer
	Folders files.Folders
	At      int
	How     FailHow
	Then    *Failing // how a later step fails, if not nil
	count   int
}

// Do carries out the step or fails.
func (f *Failing) Do(step model.Step) error {
	now := f.count
	f.count++
	if now != f.At && f.Then != nil && now == f.Then.At {
		return f.fail(step, f.Then.How)
	}
	if now != f.At {
		return f.Writer.Do(step)
	}
	return f.fail(step, f.How)
}

func (f *Failing) fail(step model.Step, how FailHow) error {
	switch how {
	case FailError:
		f.half(step)
		return ErrFail
	case FailCrashHalf:
		f.half(step)
	case FailCrashAfter:
		if err := f.Writer.Do(step); err != nil {
			return err
		}
	}
	panic(Crash)
}

// half leaves what an interrupted copy leaves. A move within one file
// system is one rename: it leaves nothing half.
func (f *Failing) half(step model.Step) {
	if step.Kind == model.StepMove {
		return
	}
	to, err := f.Folders.Abs(step.To)
	if err != nil {
		panic(err)
	}
	_ = os.MkdirAll(filepath.Dir(to), 0o755)
	_ = os.WriteFile(filepath.Join(filepath.Dir(to), model.OwnPrefix+filepath.Base(to)), []byte("half"), 0o644)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Popularimeter rates an MP3 file that Audio made as players do, in an ID3 frame
// POPM, which TagLib does not show as a tag.
func Popularimeter(t *testing.T, path string, rating byte) {
	t.Helper()
	const head = 10
	data, err := os.ReadFile(path)
	check(t, err)
	if len(data) < head || string(data[:3]) != "ID3" || data[3] != 4 {
		t.Fatalf("%s has no ID3v2.4 tag", path)
	}
	body := append([]byte("player@example.org\x00"), rating)
	frame := append([]byte{'P', 'O', 'P', 'M', 0, 0, 0, byte(len(body)), 0, 0}, body...)

	// The size of a tag is written with 7 bits a byte.
	size := 0
	for _, b := range data[6:head] {
		size = size<<7 | int(b)
	}
	size += len(frame)
	for i := range 4 {
		data[6+i] = byte(size>>(7*(3-i))) & 0x7f
	}
	check(t, os.WriteFile(path, slices.Concat(data[:head], frame, data[head:]), 0o644))
}

// OldSubtitle gives an MP4 file the subtitle as other programs write it: the item
// "©st3". TagLib neither reads nor writes that one, so it is made of the item
// of the tag spare, which goes.
func OldSubtitle(t *testing.T, path, spare, text string) {
	t.Helper()
	const meta = 4 + 4 // size and name of a box
	data, err := os.ReadFile(path)
	check(t, err)
	at := bytes.Index(data, []byte("name\x00\x00\x00\x00"+spare))
	if at < 0 {
		t.Fatalf("%s has no item %s", path, spare)
	}
	item := bytes.LastIndex(data[:at], []byte("----")) - 4
	size := int(binary.BigEndian.Uint32(data[item:]))

	// The item keeps its size: what is left of it is a box without content.
	value := binary.BigEndian.AppendUint32(nil, uint32(meta+8+len(text)))
	value = append(append(value, "data\x00\x00\x00\x01\x00\x00\x00\x00"...), text...)
	made := binary.BigEndian.AppendUint32(nil, uint32(meta+len(value)))
	made = append(append(made, "\xa9st3"...), value...)
	rest := size - len(made)
	if rest < meta {
		t.Fatalf("%q is too long for the item of %s", text, spare)
	}
	made = append(binary.BigEndian.AppendUint32(made, uint32(rest)), "free"...)
	made = append(made, make([]byte, rest-meta)...)
	copy(data[item:], made)
	check(t, os.WriteFile(path, data, 0o644))
}
