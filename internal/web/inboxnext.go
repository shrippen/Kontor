package web

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// previewStep says how much making a preview is what there is to do with a
// folder of the music.
type previewStep string

const (
	stepAside  previewStep = ""       // there is one, or something else comes first
	stepMake   previewStep = "make"   // the next step, with the release as found
	stepChoose previewStep = "choose" // the next step, once the release is chosen
)

// Next says it of a row.
func (r inboxRow) Next() previewStep {
	m := r.Music
	switch {
	case r.Current(), m.Problem.Any(), m.There != nil, !m.Bootleg && len(m.Candidates) == 0:
		return stepAside
	case !m.Bootleg && !m.Sure && len(m.Choices) > 1:
		return stepChoose
	}
	return stepMake
}

// Current says whether a preview of the row is there or being made.
func (r inboxRow) Current() bool {
	m := r.Music
	return m.Computing || m.Queued || len(m.Plan) > 0 && !m.Stale
}

// Tracks are how many tracks the preview brings.
func (r inboxRow) Tracks() (n int) {
	for _, step := range r.Music.Plan {
		if !step.Trashes && model.IsAudio(step.To) {
			n++
		}
	}
	return n
}

// Target is the folder of the library the preview brings the album to; "" for
// none to say, as where it only adds to a folder that is named already. An
// album has one folder (plan.Import), so the first track tells it.
//
//	library:Bo/Fog/1.flac -> Bo/Fog
func (r inboxRow) Target() string {
	if r.Music.Joins != "" {
		return ""
	}
	for _, step := range r.Music.Plan {
		rel, inLibrary := strings.CutPrefix(step.To, libraryPlace(""))
		if !step.Trashes && inLibrary && model.IsAudio(rel) {
			return path.Dir(rel)
		}
	}
	return ""
}

// mbSearch is where an owner looks for a release by hand.
const mbSearch = "https://musicbrainz.org/search?"

// SearchURL searches MusicBrainz for the album: by the name in the tags, else
// by that of the folder.
func (r inboxRow) SearchURL() string {
	name := path.Base(r.Music.Folder)
	if len(r.Music.Albums) > 0 && r.Music.Albums[0].Name != "" {
		name = r.Music.Albums[0].Name
	}
	return mbSearch + url.Values{"type": {"release"}, "query": {name}}.Encode()
}

// DroppedTags is how many tags, by name, the preview takes off the files.
func (r inboxRow) DroppedTags() int {
	names := map[string]bool{}
	for _, step := range r.Music.Plan {
		for _, tag := range step.Tags {
			if tag.Kind == change.TagRemoved {
				names[tag.Name] = true
			}
		}
	}
	return len(names)
}

// DroppedImages is how many files lose the pictures embedded in them.
func (r inboxRow) DroppedImages() (files int) {
	for _, step := range r.Music.Plan {
		if step.DropsImages {
			files++
		}
	}
	return files
}

// Unfold says whether the files of a preview hold something to object to.
func (r inboxRow) Unfold() bool {
	return slices.ContainsFunc(r.Music.Plan, func(step change.StepView) bool { return step.DropsImages })
}
