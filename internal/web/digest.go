package web

import (
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// digest is a change as its page tells it: what counts in the open, the rest
// folded with a number.
type digest struct {
	change.Digest
	Open  []change.TagDigest // values that are replaced or go
	Added []change.TagDigest // new in all files
	Each  []change.TagDigest // another value in nearly each file
	Tech  []change.TagDigest // what only programs read
	Way   []change.Flow      // from where to where the files go
	Kept  int                // old versions in the trash, of a change that edits in place
	Book  bool

	State model.ChangeState
	Asks  bool              // it asks whether all that goes back
	Back  []change.StepView // the steps that would take it back
	Plan  []change.StepView // for a question: all steps of the change
}

// Done says that the change stands: only then has any of this happened.
func (d digest) Done() bool { return d.State == model.StateApplied }

// Stuck says that some of it may be back already: the counts of a question are
// the most there can be.
func (d digest) Stuck() bool { return d.State == model.StateStuck }

// Comes says that what is told is still to come; else it was to.
func (d digest) Comes() bool {
	return d.State == model.StatePlanned || d.State == model.StateRunning
}

// askedDigest is the digest of the question whether to take a change back: only
// what can have happened goes back.
func askedDigest(c model.Change, steps []change.StepView) digest {
	out := digestOf(c, steps[:len(change.Reached(c))])
	out.Asks, out.Back, out.Plan = true, change.Reversal(c), steps
	out.Way = change.Digested(out.Back).Flows
	return out
}

// swapRow is a line about a tag: the values that go and those that come. Files is how
// many files it is about, 0 for all; so are those of a value.
type swapRow struct {
	Name          string
	Files         int
	Before, After []tagValue
}

type tagValue struct {
	Text   string
	Files  int
	Values int // as change.TagView has it
}

// swapRows makes the lines of tags. Files that differed and get one value are one
// line, with what each had. A question swaps before and after.
func swapRows(tags []change.TagDigest, d digest) (out []swapRow) {
	for _, tag := range tags {
		merged := swapRow{Name: tag.Name}
		for _, pair := range tag.Pairs {
			was, will := tagValue{Text: pair.Was}, []tagValue{{Text: pair.Will, Values: pair.Values}}
			if tag.Merges() {
				was.Files = pair.Files
				merged.Files += pair.Files
				merged.Before, merged.After = append(merged.Before, was), will
				continue
			}
			row := swapRow{Name: tag.Name, Files: pair.Files, Before: []tagValue{was}, After: will}
			out = append(out, row)
		}
		if tag.Merges() {
			out = append(out, merged)
		}
	}
	for i := range out {
		if out[i].Files == d.Tagged {
			out[i].Files = 0
		}
		if d.Asks {
			out[i].Before, out[i].After = out[i].After, out[i].Before
		}
	}
	return out
}

// briefly is a place, but only "Papierkorb" for one in the trash.
func briefly(place string) string {
	if trash := string(model.RootTrash) + ":"; strings.HasPrefix(place, trash) {
		return trash
	}
	return place
}

// Changed and New are how many tags the change replaces and adds.
func (d digest) Changed() int { return len(d.Tags) - d.New() }
func (d digest) New() (count int) {
	for _, tag := range d.Tags {
		if tag.Added() {
			count++
		}
	}
	return count
}

// digestOf tells a change by its steps. The tags of an edit the owner picked
// himself: none is a detail.
func digestOf(c model.Change, steps []change.StepView) digest {
	out := digest{Digest: change.Digested(steps), Book: c.Library != model.MusicLibrary, State: c.Told()}
	for _, tag := range out.Tags {
		switch {
		case tag.Merges(): // what the files had is lost: always in the open
			out.Open = append(out.Open, tag)
		case technical(tag.Name) && c.Kind != model.ChangeEdit:
			out.Tech = append(out.Tech, tag)
		case len(tag.Pairs) > namesShown:
			out.Each = append(out.Each, tag)
		case tag.Added():
			out.Added = append(out.Added, tag)
		default:
			out.Open = append(out.Open, tag)
		}
	}

	return withWay(out, c)
}

// withWay adds where the files go. A change that edits in place has no way: its
// page says in words what it is.
func withWay(out digest, c model.Change) digest {
	inPlace := c.Kind == model.ChangeEdit || c.Kind == model.ChangeText
	for _, flow := range out.Flows {
		switch {
		case c.Kind == model.ChangePicture && flow.From == model.RootTrash: // tracks copied back
		case inPlace && flow.To == model.RootTrash:
			out.Kept = len(flow.Files)
		case !inPlace:
			out.Way = append(out.Way, flow)
		}
	}
	return out
}

// technicalTags are read by programs only, as are the names and groups of
// technicalStarts and technicalEnds. The last ones repeat what other tags of an
// audiobook say.
var (
	technicalTags   = []string{"ARTISTS", "ALBUMARTISTS", "BARCODE", "GROUPING", "MVIN", "MVNM", "PART", "TVEPISODEID", "TVSHOW"}
	technicalStarts = []string{"MUSICBRAINZ_", "ACOUSTID_", "REPLAYGAIN_", "R128_"}
	technicalEnds   = []string{"_CREDIT", "SORT"}
)

func technical(name string) bool {
	if name == model.TagAlbumComment { // "deluxe edition"
		return false
	}
	return slices.Contains(technicalTags, name) ||
		slices.ContainsFunc(technicalStarts, func(start string) bool { return strings.HasPrefix(name, start) }) ||
		slices.ContainsFunc(technicalEnds, func(end string) bool { return strings.HasSuffix(name, end) })
}
