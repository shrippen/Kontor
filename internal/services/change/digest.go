package change

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"kontor/internal/model"
)

// Digest tells a change briefly and leaves nothing out:
//
//	Tags ── each tag once, with the values before and after and of how many files
//	Flows ─ from where to where its files go
//	Files ─ each step, without the tags that all files share
type Digest struct {
	Tagged int // files that get other tags
	Tags   []TagDigest
	Flows  []Flow
	Files  []StepView
}

// TagDigest is what happens to one tag in all files.
type TagDigest struct {
	Name  string
	Pairs []TagPair // the ones of most files first
}

// TagPair is a value before and after, and how many files have it so.
type TagPair struct {
	TagView
	Files int
}

// Added says whether no file had the tag.
func (t TagDigest) Added() bool {
	return !slices.ContainsFunc(t.Pairs, func(p TagPair) bool { return p.Kind != TagNew })
}

// Merges says whether files that differed get the same value: what each had is
// gone from it then.
func (t TagDigest) Merges() bool {
	return len(t.Pairs) > 1 && !t.Added() && !slices.ContainsFunc(t.Pairs, func(p TagPair) bool { return p.Will != t.Pairs[0].Will })
}

// Flow is the files a change takes from one of its folders to another.
type Flow struct {
	From, To model.Root // From is "" for files with content of their own
	Files    []string   // where they were, or a written one will be, as model.Place
	// Source and Target are the folders all of them lie in and come to.
	Source, Target string
}

// Digested makes the Digest of the steps, see View.
func Digested(steps []StepView) Digest {
	var out Digest
	pairs := map[TagView]int{}
	for _, step := range steps {
		if len(step.Tags) > 0 {
			out.Tagged++
		}
		for _, tag := range step.Tags {
			pairs[tag]++
		}
		out.Flows = flowing(out.Flows, step)
	}
	out.Tags = tagsOf(pairs)

	shared := func(tag TagView) bool { return out.Tagged > 1 && pairs[tag] == out.Tagged }
	for _, step := range steps {
		step.Tags = slices.DeleteFunc(slices.Clone(step.Tags), shared)
		out.Files = append(out.Files, step)
	}
	return out
}

// tagsOf sorts the pairs under their tags, by name.
func tagsOf(pairs map[TagView]int) (out []TagDigest) {
	byName := map[string][]TagPair{}
	for tag, files := range pairs {
		byName[tag.Name] = append(byName[tag.Name], TagPair{TagView: tag, Files: files})
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		slices.SortFunc(byName[name], func(a, b TagPair) int {
			return cmp.Or(b.Files-a.Files, strings.Compare(a.Was, b.Was), strings.Compare(a.Will, b.Will), a.Values-b.Values)
		})
		out = append(out, TagDigest{Name: name, Pairs: byName[name]})
	}
	return out
}

// flowing adds a step to the flow it belongs to.
func flowing(flows []Flow, step StepView) []Flow {
	from, to := rootOf(step.From), rootOf(step.To)
	name := step.From
	if from == "" {
		name = step.To
	}
	source, target := folderOf(name), folderOf(step.To)
	i := slices.IndexFunc(flows, func(f Flow) bool { return f.From == from && f.To == to })
	if i < 0 {
		return append(flows, Flow{From: from, To: to, Files: []string{name}, Source: source, Target: target})
	}
	flow := &flows[i]
	flow.Files, flow.Source, flow.Target = append(flow.Files, name), above(flow.Source, source), above(flow.Target, target)
	return flows
}

// above is the folder two others lie in: "inbox:auto/Fog" for its CD1 and CD2.
func above(a, b string) string {
	for a != b && !strings.HasPrefix(b, a+"/") {
		if a = folderOf(a); a == string(rootOf(a))+":" {
			return a
		}
	}
	return a
}

// folderOf is the folder a place lies in: "inbox:auto" of "inbox:auto/Fog", and
// "inbox:" of "inbox:auto".
func folderOf(place string) string {
	if at := strings.LastIndex(place, "/"); at >= 0 {
		return place[:at]
	}
	return string(rootOf(place)) + ":"
}

// rootOf is the folder of a place as model.Place writes it: "inbox" of "inbox:auto/Fog".
func rootOf(place string) model.Root {
	root, _, _ := strings.Cut(place, ":")
	return model.Root(root)
}
