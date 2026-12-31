package apply_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// An old "©st3" goes when SUBTITLE is written or emptied, for books and music
// alike, and stays when it is neither.
func TestDropOldSubtitle(t *testing.T) {
	const ext = "x.m4b"
	for name, c := range map[string]struct {
		tags model.Tags
		want []string
		old  bool
	}{
		"written": {model.Tags{"SUBTITLE": {"Now"}}, []string{"Now"}, false},
		"emptied": {model.Tags{"SUBTITLE": nil}, nil, false},
		"other":   {model.Tags{"TITLE": {"Sea"}}, []string{"Then"}, true},
	} {
		for kind, set := range map[string]func(*apply.Writer){"books": (*apply.Writer).DropTwins, "music": func(*apply.Writer) {}} {
			folders := testkit.Folders(t)
			from, to := filepath.Join(folders[model.RootInbox], ext), filepath.Join(folders[model.RootLibrary], ext)
			testkit.Audio(t, from, model.Tags{"MOOD": {"a mood long enough"}})
			testkit.OldSubtitle(t, from, "MOOD", "Then")

			writer := apply.New(folders, apply.Writable)
			set(writer)
			if err := writer.Fits(place(model.RootInbox, ext), c.tags); err != nil {
				t.Errorf("%s, %s: fits: %v", name, kind, err)
			}
			if err := writer.Do(model.Step{Kind: model.StepCopy, From: place(model.RootInbox, ext), To: place(model.RootLibrary, ext), After: c.tags}); err != nil {
				t.Errorf("%s, %s: %v", name, kind, err)
				continue
			}
			written, err := os.ReadFile(to)
			if err != nil {
				t.Fatal(err)
			}
			tags, err := scan.Tags(to)
			if err != nil || !slices.Equal(tags["SUBTITLE"], c.want) || bytes.Contains(written, []byte("\xa9st3")) != c.old {
				t.Errorf("%s, %s: %q, old there %v, %v", name, kind, tags["SUBTITLE"], bytes.Contains(written, []byte("\xa9st3")), err)
			}
		}
	}
}
