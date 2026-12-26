package plan

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// editedStamp names the folder of the trash the files are put in whose tags
// are edited; to the millisecond, as an album may be edited again at once.
const editedStamp = trashStamp + ".000-edited"

// Edit changes tags of an album where it lies. Each file goes to the trash
// and comes back as a copy with the new tags, so undo brings the very file
// back:
//
//	library/A/1.flac ─► trash/…-edited/A/1.flac ─► library/A/1.flac (tagged)
//
// Only the tags named are touched, not other spellings of them as in an
// import: "MIXER" stays when "ENGINEER" changes.
// A track whose tags are as wished already is left alone. Wish.Path is not
// used: no file gets another name.
func Edit(title, folder string, wishes []Wish, now time.Time) (model.Change, error) {
	change := model.Change{Kind: model.ChangeEdit, Title: title, Folder: folder, State: model.StatePlanned}
	trash := now.UTC().Format(editedStamp)

	for _, wish := range wishes {
		here := wish.Track.Place
		if here.Root != model.RootLibrary || path.Dir(here.Rel) != folder {
			return model.Change{}, fmt.Errorf("%w: %s is not in %q", ErrPlan, here, folder)
		}
		before, after := exact(wish.Track.Tags, wish.Tags)
		if len(after) == 0 {
			continue
		}

		kept := model.Place{Root: model.RootTrash, Rel: path.Join(trash, here.Rel)}
		change.Steps = append(change.Steps,
			model.Step{Kind: model.StepMove, From: here, To: kept, FromSum: wish.Sum},
			model.Step{Kind: model.StepCopy, From: kept, To: here, FromSum: wish.Sum, Before: before, After: after})
	}
	if len(change.Steps) == 0 {
		return model.Change{}, ErrSame
	}
	return change, nil
}

// Rewrite puts a file of the library in the trash and writes this text in its
// place, under the same name; undo brings the very file back:
//
//	library/A/desc.txt ─► trash/…-edited/A/desc.txt, text ─► library/A/desc.txt
func Rewrite(title, file, sum, text string, now time.Time) model.Change {
	here := model.Place{Root: model.RootLibrary, Rel: file}
	kept := model.Place{Root: model.RootTrash, Rel: path.Join(now.UTC().Format(editedStamp), file)}
	return model.Change{Kind: model.ChangeText, Title: title, Folder: path.Dir(file), State: model.StatePlanned, Steps: []model.Step{
		{Kind: model.StepMove, From: here, To: kept, FromSum: sum},
		{Kind: model.StepWrite, From: here, To: here, FromSum: model.ContentSum(text), Content: text},
	}}
}

// exact is diff by the very names of the tags.
func exact(now, want model.Tags) (before, after model.Tags) {
	before, after = model.Tags{}, model.Tags{}
	for name, values := range want {
		if !slices.Equal(now[name], values) {
			before[name], after[name] = now[name], values
		}
	}
	return before, after
}

// SameTag says whether two names stand for the same tag, as "YEAR" and
// "DATE" do.
func SameTag(a, b string) bool { return TagKey(a) == TagKey(b) }

// plurals are the tags that list the names another has in one value.
var plurals = map[string]string{"ARTISTS": "ARTIST", "ALBUMARTISTS": "ALBUMARTIST"}

// KeptNames are the tags one protection covers (T-03): "ARTISTS" gives ARTIST
// and ARTISTS, "GENRE" itself. "ARTIST_CREDIT" stands for itself.
func KeptNames(tag string) []string {
	key := TagKey(tag)
	one := cmp.Or(plurals[key], key)
	for list, single := range plurals {
		if single == one {
			return []string{one, list}
		}
	}
	return []string{tag}
}

// SameKept says whether two tags are one protected field.
func SameKept(a, b string) bool {
	return slices.ContainsFunc(KeptNames(a), func(name string) bool { return SameTag(name, b) })
}

// TagKey is the one name of a tag, e.g. "DATE" for "year".
func TagKey(name string) string { return wrkit.NormKey(name) }
