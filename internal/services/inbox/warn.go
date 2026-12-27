package inbox

import (
	"slices"
	"strings"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Warning is a reason for which a pass does not import an album by itself.
// Those the owner does not settle by looking at the preview warn him: the
// one button for all leaves such an album out.
type Warning string

const (
	WarnDamaged   Warning = "damaged"   // files of it are not whole (E-13)
	WarnUnchecked Warning = "unchecked" // nobody has checked whether they are
	WarnEnding    Warning = "ending"    // an extension does not fit the content (#288)
	WarnMixed     Warning = "mixed"     // its files belong to several albums (E-12)
	WarnJoins     Warning = "joins"     // the preview adds tracks to an album that is there
	WarnLacking   Warning = "lacking"   // it lacks tracks of its release (E-09)
	WarnReplaces  Warning = "replaces"  // the preview puts an album in the trash
	WarnLoses     Warning = "loses"     // titles or quality would be lost by that (Z-12)
	WarnUnproven  Warning = "unproven"  // the new album is not shown to be better
	WarnTaken     Warning = "taken"     // the folder it would take is there
	WarnThere     Warning = "there"     // it is in the library already (E-10)
	WarnShut      Warning = "shut"      // it may lie in a library folder Kontor cannot read
	WarnFailed    Warning = "failed"    // the last try on it failed
	WarnUndone    Warning = "undone"    // the owner took its import back

	// The excused ones, see excused.
	doubtLane       Warning = "lane"
	doubtUnsure     Warning = "unsure"
	doubtUnsearched Warning = "unsearched"
	doubtUnsettled  Warning = "unsettled"
	doubtPreviewed  Warning = "previewed"
)

// excused are the reasons that are none against storing a preview the owner
// has seen, each with why.
var excused = map[Warning]string{
	doubtLane:       "a preview the owner made; AtOnce takes no other lane outside auto",
	doubtUnsure:     "the preview shows the release he takes, in place of a match of 95 %",
	doubtUnsearched: "a moved folder is searched again; its preview holds until then",
	doubtUnsettled:  "a changed folder makes the preview stale, and the ask is dropped",
	doubtPreviewed:  "that preview is what gets stored",
}

// severity orders the warnings, the most serious first.
var severity = []Warning{WarnDamaged, WarnUnchecked, WarnEnding, WarnMixed, WarnJoins, WarnLacking, WarnLoses, WarnUnproven, WarnReplaces, WarnTaken, WarnThere, WarnShut, WarnFailed, WarnUndone}

// doubts are why a search is not imported by itself as the release c. ready,
// importSure and importLocked have the reasons that are not in the search.
func doubts(f model.Found, c model.Candidate, sure int) (out []Warning) {
	add := func(holds bool, why Warning) {
		if holds {
			out = append(out, why)
		}
	}
	add(!strings.HasPrefix(f.Folder, autoLane+"/"), doubtLane)
	add(f.Problem != "" && f.Existing == "", WarnFailed)
	add(f.Existing != "", WarnTaken)
	add(mixed(f), WarnMixed)
	add(len(f.Damaged) > 0, WarnDamaged)
	add(f.Damaged == nil || f.Misnamed == nil, WarnUnchecked)
	add(len(f.Misnamed) > 0, WarnEnding)
	add(c.Missing > 0, WarnLacking)
	add(len(f.Candidates) == 0 || c.Unscored != "" || c.Untold || c.Wide || c.Tied || !match.Sure(c.Match, sure), doubtUnsure)
	add(f.Tries == unsearched, doubtUnsearched)
	return out
}

// AtOnce says whether the one button for all may take the album: one of auto or
// preview with nothing against it. Those of prepare and bootleg the owner stores
// one by one; a pass imports neither.
func (r Result) AtOnce() bool {
	lane, _, _ := strings.Cut(r.Folder, "/")
	return (lane == autoLane || lane == previewLane) && len(r.Warnings()) == 0
}

// Prepared says whether the folder lies in prepare: the one button for all
// takes none of those, unlike what else is ready there.
func (r Result) Prepared() bool { return waits(r.Folder) }

// Warnings are those that hold for the folder, the most serious first; none
// once its import stands.
func (r Result) Warnings() (out []Warning) {
	if r.Import == model.StateApplied {
		return nil
	}
	release := r.release
	if release.ReleaseID == "" && len(r.Candidates) > 0 {
		release = r.Candidates[0]
	}

	// The threshold tells only how sure, which the owner settles himself.
	out = doubts(r.Found, release, 0)
	switch {
	case r.Joins != "": // the album it adds to is there, on purpose
		out = append(out, WarnJoins)
	case r.Replaces != "":
		out = append(out, WarnReplaces)
	case r.There != nil && r.There.Kind == ThereFolder:
		out = append(out, WarnTaken)
	case r.There != nil:
		out = append(out, WarnThere)
	}
	for _, d := range r.Doubts {
		out = append(out, warningOf(d.Kind))
	}
	if r.short {
		out = append(out, WarnLacking)
	}
	// Only a preview can be stored past the folders a pass waits for.
	if r.shut && r.Seen() != 0 {
		out = append(out, WarnShut)
	}
	if r.Import == model.StateUndone {
		out = append(out, WarnUndone)
	}

	out = slices.DeleteFunc(out, func(w Warning) bool { return excused[w] != "" })
	slices.SortFunc(out, func(a, b Warning) int { return slices.Index(severity, a) - slices.Index(severity, b) })
	return slices.Compact(out)
}

// Loses says whether storing the preview would lose a title or quality, as the
// warning of the row does.
func (r Result) Loses() bool {
	return slices.ContainsFunc(r.Doubts, func(d model.Doubt) bool { return warningOf(d.Kind) == WarnLoses })
}

func warningOf(kind model.DoubtKind) Warning {
	switch kind {
	case model.DoubtLost, model.DoubtWorse, model.DoubtDamaged:
		return WarnLoses
	}
	return WarnUnproven
}

// discCheck says whether short also looks for a disc that lacks as a whole.
type discCheck int

const (
	// discsScored: the release was scored, which counted what lacks (E-09).
	discsScored discCheck = iota
	// discsTagged: only the tags of the preview tell, as for a release typed by
	// its ID. They count discs without audio too: a DVD then reads as lacking.
	discsTagged
)

// short says whether a preview stores fewer tracks than the release has.
func short(planned model.Change, check discCheck) bool {
	total, have, discs := map[int]int{}, map[int]int{}, 0
	for _, step := range planned.Steps {
		tracks := wrkit.Number(step.After, model.TagTrackTotal)
		if step.Kind != model.StepCopy || tracks == 0 {
			continue
		}
		disc := max(wrkit.Number(step.After, model.TagDisc), 1)
		total[disc] = tracks
		have[disc]++
		discs = max(discs, wrkit.Number(step.After, model.TagDiscTotal))
	}
	for disc, tracks := range total {
		if have[disc] < tracks {
			return true
		}
	}
	return check == discsTagged && len(total) > 0 && discs > len(total)
}

// checkOf says how to look for what a preview of the release lacks.
func checkOf(candidates []model.Candidate, release model.Candidate) discCheck {
	for _, c := range candidates {
		if c.ReleaseID == release.ReleaseID && c.Unscored == "" {
			return discsScored
		}
	}
	return discsTagged
}
