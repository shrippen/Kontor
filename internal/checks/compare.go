package checks

import (
	"maps"
	"slices"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Compare lists, tag by tag, what each track has and what it would get (T-02):
// wanted[i] belongs to tracks[i]. A tag a wish lacks is not compared, an
// empty one means "remove". also[i], if given, is right too: an artist in
// the other script.
func Compare(tracks []model.TrackRow, wanted, also []model.Tags) []model.FieldDiff {
	names := map[string]bool{}
	for _, tags := range wanted {
		for name := range tags {
			names[name] = true
		}
	}

	var out []model.FieldDiff
	for _, name := range slices.Sorted(maps.Keys(names)) {
		out = append(out, fieldDiff(name, tracks, wanted, also))
	}
	return out
}

// fieldDiff is one tag over the tracks. Titles are listed per file, what all
// tracks share once.
func fieldDiff(name string, tracks []model.TrackRow, wanted, also []model.Tags) model.FieldDiff {
	out := model.FieldDiff{Tag: name, Album: name != model.TagTitle}
	var all, differ []model.DiffRow
	for i, track := range tracks {
		now, ok := wanted[i][name]
		if !ok {
			out.Album = false
			continue
		}
		row := model.DiffRow{File: track.Name, Is: wrkit.Values(track.Tags, name), Now: now}
		all = append(all, row)
		out.Album = out.Album && slices.Equal(row.Is, all[0].Is) && slices.Equal(row.Now, all[0].Now)
		if slices.Equal(row.Is, now) || also != nil && len(also[i][name]) > 0 && slices.Equal(row.Is, also[i][name]) {
			continue
		}
		differ = append(differ, row)
	}

	out.Differ = len(differ) > 0
	out.Rows = differ
	if !out.Differ {
		out.Rows = all
	}
	if out.Album && len(out.Rows) > 0 {
		out.Rows = []model.DiffRow{{Is: out.Rows[0].Is, Now: out.Rows[0].Now}}
	}
	return out
}
