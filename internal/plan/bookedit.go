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

// BookEditing is a book of a library that is to say something else, or to get
// another cover.
type BookEditing struct {
	Folder   string
	Was, Now model.Book // Was.Title and the like: "" where the tags say nothing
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
// first: that is the one a page shows. Nothing moves: whether the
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
		wish.Tags = seriesKept(tags, wish.Track.Tags, b.Now.Series)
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

// seriesKept are the tags for one file if the series changes: its first one is
// what now says, the others it has stay, and GROUPING goes only with the last.
func seriesKept(tags, has model.Tags, now []model.BookSeries) model.Tags {
	if _, changed := tags[model.TagSeries]; !changed {
		return tags
	}
	var all []model.BookSeries
	if len(now) > 0 && now[0].Name != "" {
		all = append(all, now[0])
	}
	if had := allSeries(has); len(had) > 1 {
		all = append(all, had[1:]...)
	}
	if len(all) == 0 {
		return tags
	}

	out := maps.Clone(tags)
	delete(out, tagGrouping)
	source := anyTag(has, seriesTags...)
	joined := len(source) == 1 && strings.Contains(source[0], seriesSep)
	out[model.TagSeries], out[model.TagSeriesPart] = seriesValues(all, joined)
	return out
}

// allSeries are the series of a file, of which ReadBook tells the first:
//
//	SERIES "Saga", "All Books"  SERIES-PART "1", "7"
//	SERIES "Saga #1; All Books #7"
func allSeries(tags model.Tags) (out []model.BookSeries) {
	parts := anyTag(tags, partTags...)
	for _, value := range anyTag(tags, seriesTags...) {
		for one := range strings.SplitSeq(value, seriesSep) {
			name, part := model.SplitSeries(strings.TrimSpace(one))
			if name == "" {
				continue
			}
			if i := len(out); i < len(parts) && strings.TrimSpace(parts[i]) != "" {
				part = strings.TrimSpace(parts[i])
			}
			out = append(out, model.BookSeries{Name: name, Part: part})
		}
	}
	return out
}

// seriesValues are SERIES and SERIES-PART. The two pair by their position, and
// an empty part may be lost or skipped: then the number goes into the name, as
// it does where the file had all series in one value.
func seriesValues(all []model.BookSeries, joined bool) (series, parts []string) {
	var numbered []string
	gap := false
	for i, one := range all {
		series = append(series, one.Name)
		if one.Part == "" {
			numbered = append(numbered, one.Name)
			continue
		}
		numbered = append(numbered, one.Name+" #"+one.Part)
		gap = gap || len(parts) < i
		for len(parts) < i {
			parts = append(parts, "")
		}
		parts = append(parts, one.Part)
	}
	switch {
	case len(all) > 1 && joined:
		return []string{strings.Join(numbered, seriesSep+" ")}, nil
	case gap:
		return numbered, nil
	}
	return series, parts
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
