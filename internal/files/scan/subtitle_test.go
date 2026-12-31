package scan_test

import (
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The subtitle other programs write as "©st3" counts, unless there is a
// SUBTITLE.
func TestOldSubtitle(t *testing.T) {
	for name, c := range map[string]struct {
		file string
		tags model.Tags
		want []string
	}{
		"old alone": {"x.m4b", model.Tags{"MOOD": {"a mood long enough"}}, []string{"Then"}},
		"m4a":       {"x.m4a", model.Tags{"MOOD": {"a mood long enough"}}, []string{"Then"}},
		"both":      {"x.m4b", model.Tags{"MOOD": {"a mood long enough"}, "SUBTITLE": {"Now"}}, []string{"Now"}},
	} {
		folders := testkit.Folders(t)
		path := filepath.Join(folders[model.RootInbox], "a", c.file)
		testkit.Audio(t, path, c.tags)
		testkit.OldSubtitle(t, path, "MOOD", "Then")

		tags, err := scan.Tags(path)
		if err != nil || !slices.Equal(tags["SUBTITLE"], c.want) {
			t.Errorf("%s: tags %q %v, want %q", name, tags["SUBTITLE"], err, c.want)
		}
		found, err := scan.Folder(folders, model.Place{Root: model.RootInbox, Rel: "a"})
		if err != nil || !slices.Equal(found.Tracks[0].Tags["SUBTITLE"], c.want) {
			t.Errorf("%s: folder %v %v, want %q", name, found.Tracks, err, c.want)
		}
	}
}
