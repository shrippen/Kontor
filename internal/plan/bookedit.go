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

// seriesSep parts several series in one value.
const seriesSep = ";"

// ErrPart means a part cannot be written so that it reads as it is.
var ErrPart = model.BadInput("this part cannot be written beside the other series")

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
// Only the tags of the changed fields are touched, and of the series only the
// first: that is the one a page shows. A tag goes only if it names what was
// changed. Nothing moves: whether the
// folder still fits the path rules is another matter.
func EditBook(b BookEditing, now time.Time) (model.Change, error) {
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
		if wish.Tags, err = wishedFor(b, tags, wish.Track.Tags); err != nil {
			return nil, nil, err
		}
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

// wishedFor are the tags for one file: what the fields ask, without removing
// what names something else.
func wishedFor(b BookEditing, tags, has model.Tags) (model.Tags, error) {
	out := maps.Clone(tags)
	keepTexts(out, has, b.Was.Description, b.Now.Description)
	if _, changed := out[model.TagSeries]; !changed {
		return out, nil
	}
	return out, keepSeries(out, has, b.Now.Series)
}

// keepTexts spares a text that is not the old description, unless there is to
// be none at all: then it would be read as one.
//
//	PODCASTDESC "Old." ─► "New."; COMMENT "Ripped by me." stays
func keepTexts(out, has model.Tags, was, now string) {
	if now == "" {
		return
	}
	clean := func(text string) string { return model.Book{Description: text}.Clean().Description }
	old := []string{clean(was), clean(ReadBook(has).Description)}
	for _, name := range []string{tagDescription, tagComment} {
		text := clean(strings.Join(has[name], "\n"))
		if values, listed := out[name]; listed && values == nil && text != "" && !slices.Contains(old, text) {
			delete(out, name)
		}
	}
}

// keepSeries makes the first series of a file what now says. The others stay,
// in SERIES and in every tag that names them; with the last one all go.
func keepSeries(out, has model.Tags, now []model.BookSeries) error {
	had := allSeries(has)
	var all []model.BookSeries
	if len(now) > 0 && now[0].Name != "" {
		all = append(all, now[0])
	}
	for _, one := range had[min(1, len(had)):] {
		if !slices.ContainsFunc(all, func(other model.BookSeries) bool { return other.Name == one.Name }) {
			all = append(all, one)
		}
	}
	if len(all) == 0 {
		return nil
	}

	source := anyTag(has, seriesTags...)
	series, parts, err := seriesValues(all, len(source) == 1 && strings.Contains(source[0], seriesSep))
	if err != nil {
		return err
	}
	out[model.TagSeries], out[model.TagSeriesPart] = series, parts
	delete(out, tagGrouping)
	if len(had) > 0 {
		keepOthers(out, has, had[0])
	}
	return nil
}

// keepOthers spares the show, movement and part tags that do not speak of the
// old first series.
func keepOthers(out, has model.Tags, old model.BookSeries) {
	written := out[model.TagSeriesPart] != nil
	// A part without a name is read as that of the first series.
	spare := func(tag string) {
		if part := firstTag(has, tag); part != "" && part != old.Part && written {
			delete(out, tag)
		}
	}
	spare(tagPart)

	// The one the series were read from is now in SERIES.
	converted := ""
	for _, tag := range seriesTags {
		if anyTag(has, tag) != nil {
			converted = tag
			break
		}
	}
	for part, name := range episodeOf {
		named := seriesIn(anyTag(has, name))
		if len(named) == 0 {
			spare(part)
			continue
		}
		other := slices.ContainsFunc(named, func(one model.BookSeries) bool { return one.Name != old.Name })
		if name != converted && other {
			delete(out, name)
			delete(out, part)
		}
	}
}

// seriesValues are SERIES and SERIES-PART. The two pair by their position, and
// an empty part may be lost or skipped: then the number goes into the name, as
// it does where the file had all series in one value. A part that cannot be
// read back from a name keeps to SERIES-PART, or is refused.
func seriesValues(all []model.BookSeries, joined bool) (series, parts []string, err error) {
	var numbered []string
	gap, readable := false, true
	for i, one := range all {
		series = append(series, one.Name)
		if one.Part == "" {
			numbered = append(numbered, one.Name)
			continue
		}
		if strings.Contains(one.Part, seriesSep) {
			return nil, nil, ErrPart
		}
		text := one.Name + " #" + one.Part
		name, part := model.SplitSeries(text)
		readable = readable && name == one.Name && part == one.Part
		numbered = append(numbered, text)
		gap = gap || len(parts) < i
		for len(parts) < i {
			parts = append(parts, "")
		}
		parts = append(parts, one.Part)
	}
	switch {
	case gap && !readable:
		return nil, nil, ErrPart
	case len(all) > 1 && joined && readable:
		return []string{strings.Join(numbered, seriesSep+" ")}, nil, nil
	case gap:
		return numbered, nil, nil
	}
	return series, parts, nil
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
	for _, group := range [][]string{slices.Concat(seriesTags, partTags), {tagDescItem, tagDescription, tagComment}} {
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
