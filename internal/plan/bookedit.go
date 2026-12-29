package plan

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

// BookEditing is a book of a library that is to say something else, or to get
// another cover.
type BookEditing struct {
	Folder   string
	Was, Now model.Book // what a page showed and what it is to say; only what differs is written
	Tracks   []Wish     // every audio file, with Track and Sum
	Texts    []Kept     // the desc.txt and reader.txt of the folder itself
	Covers   []Kept     // its cover.* files
	Cover    *Picture   // the new one, or nil
}

// EditBook changes what a book says, and its cover, as one change. Files go to
// the trash and come back as copies, as in Edit; texts and covers are written
// anew, as in Swap:
//
//	A/x.m4b ─► trash/…-edited/A/x.m4b ─► A/x.m4b (tagged, without picture)
//	A/desc.txt, A/cover.png ─► trash ─► A/desc.txt, A/cover.jpg written
//
// Only the tags of the changed fields are touched; series and part only where
// all files speak of one, see SeriesUnclear. Nothing moves: whether the folder
// still fits the path rules is another matter.
func EditBook(b BookEditing, now time.Time) (model.Change, error) {
	if err := seriesKept(b); err != nil {
		return model.Change{}, err
	}
	tags := bookDiff(b.Was, b.Now)
	// Of one file of many the title is that of a chapter.
	if len(b.Tracks) > 1 {
		delete(tags, model.TagTitle)
	}

	change := model.Change{Kind: model.ChangeEdit, Title: b.Now.Title, Folder: b.Folder, State: model.StatePlanned}
	steps, edited, err := retagged(b, tags, now)
	if err != nil {
		return model.Change{}, err
	}
	change.Steps = steps

	swap, texts := swapped(b, edited)
	written, err := Swap(swap, now)
	if err != nil && !errors.Is(err, ErrSame) {
		return model.Change{}, err
	}
	change.Steps = append(change.Steps, written.Steps...)
	if len(change.Steps) == 0 {
		return model.Change{}, ErrSame
	}
	// Pictures alone are named as such in the history.
	if len(edited) == 0 && !texts {
		change.Kind = model.ChangePicture
	}
	return change, nil
}

// retagged are the steps of the files whose tags change, folder by folder, as
// Edit takes one folder; edited are these files. With a new cover their own
// pictures go, so no file shows another.
func retagged(b BookEditing, tags model.Tags, now time.Time) (steps []model.Step, edited map[model.Place]bool, err error) {
	folders, wished := map[string][]Wish{}, map[model.Place]Wish{}
	for _, wish := range b.Tracks {
		has := wish.Track.Tags
		wish.Tags = maps.Clone(tags)
		keepOthers(wish.Tags, has, b.Was, b.Now, allOthers)
		wished[wish.Track.Place] = wish
		folder := path.Dir(wish.Track.Place.Rel)
		folders[folder] = append(folders[folder], wish)
	}

	edited = map[model.Place]bool{}
	for _, folder := range slices.Sorted(maps.Keys(folders)) {
		one, err := Edit(b.Now.Title, folder, folders[folder], now)
		if errors.Is(err, ErrSame) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		steps = append(steps, one.Steps...)
	}

	pictured := map[model.Place]bool{}
	for _, wish := range b.Tracks {
		pictured[wish.Track.Place] = b.Cover != nil && wish.Track.Pictures > 0
	}
	for i, step := range steps {
		if step.Kind != model.StepCopy {
			continue
		}
		edited[step.To] = true
		named(step, wished[step.To])
		if pictured[step.To] {
			steps[i].Images = model.ImagesDrop
		}
	}
	return steps, edited, nil
}

// named puts into a step every tag wished for, also what the file has already
// or lacks: another program may keep it under the same name where the scan does
// not see it, and the writer drops that, see Book.
func named(step model.Step, wish Wish) {
	for name, values := range wish.Tags {
		step.Before[name], step.After[name] = wish.Track.Tags[name], values
	}
}

// swapped is what is written anew: the text files of the changed fields, and
// the cover. texts says whether a text is among it.
func swapped(b BookEditing, edited map[model.Place]bool) (swap Pictures, texts bool) {
	swap = Pictures{Title: b.Now.Title, Folder: b.Folder}
	text := func(name, was, now string) {
		if was == now {
			return
		}
		texts = true
		for _, file := range b.Texts {
			if strings.EqualFold(path.Base(file.Place.Rel), name) {
				swap.Old = append(swap.Old, file)
			}
		}
		if now != "" {
			place := model.Place{Root: model.RootLibrary, Rel: path.Join(b.Folder, name)}
			swap.New = append(swap.New, Picture{Place: place, Content: now + "\n"})
		}
	}
	text(model.BookDesc, b.Was.Description, b.Now.Description)
	text(model.BookReader, strings.Join(b.Was.Narrators, model.PeopleSep), strings.Join(b.Now.Narrators, model.PeopleSep))

	if b.Cover == nil {
		return swap, texts
	}
	swap.Old = append(swap.Old, b.Covers...)
	swap.New = append(swap.New, *b.Cover)
	for _, wish := range b.Tracks {
		if wish.Track.Pictures > 0 && !edited[wish.Track.Place] {
			swap.Strip = append(swap.Strip, Kept{Place: wish.Track.Place, Sum: wish.Sum})
		}
	}
	return swap, texts
}

// bookDiff are the tags to write for what differs between two books, by the
// names BookTags and ReadBook know; nil removes. Tags read in each other's
// place change together, else the old one would show again:
//
//	series "Weather" ─► "" removes SERIES, and also MVNM, GROUPING, TVSHOW
func bookDiff(was, now model.Book) model.Tags {
	old, want := BookTags(was), BookTags(now)
	maps.Copy(want, emptied(was, now))

	out := model.Tags{}
	differs := func(name string) bool {
		values, there := old[name]
		return !there || !slices.Equal(values, want[name])
	}
	for name, values := range want {
		if differs(name) {
			out[name] = values
		}
	}
	groups := [][]string{slices.Concat(seriesTags, partTags), {tagDescItem, tagDescription, tagComment},
		{model.TagSubtitle, tagSubtitleFrame}, {model.TagPublisher, tagPublisherFrame, model.TagLabel}}
	for _, group := range groups {
		if !slices.ContainsFunc(group, func(name string) bool { _, changed := out[name]; return changed }) {
			continue
		}
		for _, name := range group {
			if values, there := want[name]; there {
				out[name] = values
			}
		}
	}
	return out
}

// otherName are tags read where the first of their field is missing.
type otherName struct {
	names []string
	field func(model.Book) string
}

// houseOthers are spared by an import too, allOthers by an edit: an import
// replaces the description under all its names.
var (
	houseOthers = []otherName{
		{[]string{tagSubtitleFrame}, func(b model.Book) string { return b.Subtitle }},
		{[]string{tagPublisherFrame, model.TagLabel}, func(b model.Book) string { return b.Publisher }},
	}
	allOthers = append([]otherName{
		{[]string{tagDescription, tagComment}, func(b model.Book) string { return b.Description }},
	}, houseOthers...)
)

// keepOthers spares a tag of another name that does not say what the field
// said, unless there is to be nothing at all: then it would be read.
//
//	PODCASTDESC "Old." ─► "New."; COMMENT "Ripped by me." stays
func keepOthers(out, has model.Tags, was, now model.Book, others []otherName) {
	clean := func(f otherName, text string) string {
		return f.field(model.Book{Description: text, Subtitle: text, Publisher: text}.Clean())
	}
	read := ReadBook(has)
	for _, f := range others {
		if f.field(now) == "" {
			continue
		}
		old := []string{clean(f, f.field(was)), clean(f, f.field(read))}
		for _, name := range f.names {
			text := clean(f, strings.Join(has[name], "\n"))
			if values, listed := out[name]; listed && values == nil && text != "" && !slices.Contains(old, text) {
				delete(out, name)
			}
		}
	}
}
