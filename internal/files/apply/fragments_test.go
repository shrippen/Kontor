package apply_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// An MP4 in fragments, as streams are saved, plays the same after its tags were
// written (#392): the bytes of the sound were whole, but only the first
// fragment was still found.
func TestWriteFragments(t *testing.T) {
	folders := testkit.Folders(t)
	from := filepath.Join(folders[model.RootInbox], "x.m4a")
	run(t, "-f", "lavfi", "-i", "sine=440:duration=3", "-movflags", "frag_keyframe+empty_moov", "-frag_duration", "500000", from)

	step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x.m4a"), To: place(model.RootLibrary, "x.m4a"),
		After: model.Tags{"TITLE": {"Fog"}}}
	if err := apply.New(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}

	before := run(t, "-i", from, "-f", "md5", "-")
	if after := run(t, "-i", filepath.Join(folders[model.RootLibrary], "x.m4a"), "-f", "md5", "-"); after != before {
		t.Errorf("sound was %s, is %s", before, after)
	}
}

func run(t *testing.T, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	out, err := exec.Command("ffmpeg", append([]string{"-v", "error"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	return string(out)
}
