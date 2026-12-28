package books

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// The further steps of TestAutoNeverUnasked.

// inside are the files of a folder of the inbox, at any depth.
func (j *jumble) inside(t *testing.T, folder string) (out []string) {
	t.Helper()
	must(t, fs.WalkDir(os.DirFS(j.path(newShelf+folder)), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, name)
		}
		return err
	}))
	return out
}

func (j *jumble) copies(t *testing.T) {
	one := j.folder(t)
	if one == "" {
		return
	}
	to := j.name()
	for _, file := range j.inside(t, one) {
		data, err := os.ReadFile(j.path(newShelf + one + "/" + file))
		must(t, err)
		must(t, os.MkdirAll(path.Dir(j.path(newShelf+to+"/"+file)), 0o755))
		write(t, j.path(newShelf+to+"/"+file), string(data))
	}
	j.log = append(j.log, "copy "+one+" to "+to)
}

// ownsAll notes all books a waiting one names as his.
func (j *jumble) ownsAll(t *testing.T, book model.WaitingBook, how string) {
	t.Helper()
	for _, file := range book.Files[:book.Audio] {
		if file.Said != nil && file.Said.ASIN != "" {
			j.owns(t, file.Said.ASIN, how)
		}
	}
}

func (j *jumble) pick(t *testing.T) (Arrival, bool) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	if len(all) == 0 {
		return Arrival{}, false
	}
	return all[j.draw.IntN(len(all))], true
}

// types enters on the page what the files may not say.
func (j *jumble) types(t *testing.T) {
	t.Helper()
	one, ok := j.pick(t)
	edits := []Edits{{FieldTitle: "Mist"}, {FieldAuthors: "Bo"}, {FieldASIN: "B900000001"}}[j.draw.IntN(3)]
	if !ok || j.Save(one.Folder, edits) != nil {
		return
	}
	j.ownsAll(t, one.WaitingBook, "typed in")
	j.log = append(j.log, "type in "+one.Folder)
}

// stores takes a book in as the owner does, as it is or corrected.
func (j *jumble) stores(t *testing.T) {
	t.Helper()
	one, ok := j.pick(t)
	edits := []Edits{nil, {FieldYear: begunYear}, {FieldASIN: "B900000002"}}[j.draw.IntN(3)]
	if !ok || j.AskPreview(one.Folder, edits) != nil {
		return
	}
	j.ownsAll(t, one.WaitingBook, "begun")
	j.idle(t)
	found, err := j.Arrival(one.Folder)
	if err != nil {
		return // it left the inbox meanwhile
	}
	shown := ""
	if found.Mix != nil {
		shown = found.Mix.Seen()
	}
	if found.Plan == 0 || j.StoreMixed(one.Folder, found.Plan, shown) != nil {
		return
	}
	j.idle(t)
	j.scanned(t)

	// His own import does not count.
	j.ownsAll(t, one.WaitingBook, "taken in")
	if asin := found.Wanted().ASIN; asin != "" {
		j.owns(t, asin, "taken in")
	}
	j.log = append(j.log, "store "+one.Folder)
}

// returns moves a book of the library back into the inbox.
func (j *jumble) returns(t *testing.T) {
	t.Helper()
	j.scanned(t)
	root := j.folders[novels][model.RootLibrary]
	var all []string
	must(t, fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && IsM4B(name) && name != furniture {
			all = append(all, path.Dir(name))
		}
		return err
	}))
	if len(all) == 0 {
		return
	}
	from, to := all[j.draw.IntN(len(all))], j.name()
	card, err := j.shelves[novels].Books.Get(from)
	if err != nil {
		return // the catalogue has it not
	}
	must(t, os.MkdirAll(j.path(newShelf), 0o755))
	must(t, os.Rename(filepath.Join(root, from), j.path(newShelf+to)))
	j.scanned(t)
	if card.ASIN != "" {
		j.owns(t, card.ASIN, "in the library")
	}
	j.log = append(j.log, "return "+from+" as "+to)
}

func (j *jumble) chapters() {
	if j.unchapter {
		j.UseChapters(broken{})
		return
	}
	j.UseChapters(noChapters{})
}

// unchapters has the reading of chapters fail for a while.
func (j *jumble) unchapters(*testing.T) {
	j.unchapter = !j.unchapter
	j.chapters()
	j.log = append(j.log, "chapters fail or not")
}

// unreads has all files be read again, as after an update.
func (j *jumble) unreads(t *testing.T) {
	t.Helper()
	_, err := j.db.Exec(`UPDATE waiting_books SET entry = json_set(entry, '$.Again', json('true'), '$.Files',
		json((SELECT json_group_array(json(json_remove(value, '$.Said'))) FROM json_each(entry, '$.Files'))))`)
	must(t, err)
	j.restarts(t)
	j.log = append(j.log, "update")
}

// readOnly has Kontor start read-only for a while.
func (j *jumble) readOnly(t *testing.T) {
	t.Helper()
	j.restart(t)
	j.in.Queue = jobs.New() // never served
	j.glance(context.Background())
	j.restarts(t)
	j.log = append(j.log, "read-only")
}

// spoils lays a file that cannot be read, or whose name is not UTF-8, beside a book, or
// removes those.
func (j *jumble) spoils(t *testing.T) {
	one := j.folder(t)
	if one == "" {
		return
	}
	spoiled := slices.DeleteFunc(j.inside(t, one), func(name string) bool { return !strings.HasPrefix(path.Base(name), "bad") })
	for _, name := range spoiled {
		must(t, os.Remove(j.path(newShelf+one+"/"+name)))
	}
	if len(spoiled) == 0 {
		write(t, j.path(newShelf+one+"/"+[]string{"bad.m4a", "bad\xff.mp3"}[j.draw.IntN(2)]), "no sound")
	}
	j.log = append(j.log, "spoil or heal "+one)
}
