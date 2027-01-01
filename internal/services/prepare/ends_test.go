package prepare

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/checks"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A replacement judges the ends of the old album as the damage check does: an
// MP3 without a frame count that ends inside a frame is frayed if it faded
// out, and keeps its length; a loud one stays cut.
func TestOldOfEnds(t *testing.T) {
	client, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	folders := testkit.Folders(t)
	old := filepath.Join(folders[model.RootLibrary], "Ann/Old")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	testkit.Broken(t, filepath.Join(old, "faded.mp3"), testkit.Faded)
	testkit.Broken(t, filepath.Join(old, "loud.mp3"), testkit.Loud)
	p := &Planner{folders: folders, albums: repos.NewAlbums(testkit.Database(t))}
	p.UseEars(client)

	got, err := p.oldOf(context.Background(), "Ann/Old")
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	for _, track := range got.Tracks {
		problems = append(problems, track.Problem)
	}
	if want := []string{"", string(model.Cut)}; !slices.Equal(problems, want) {
		t.Errorf("problems %q, want %q", problems, want)
	}
	if want := []bool{true, false}; !slices.Equal(got.Frayed, want) {
		t.Errorf("frayed %v, want %v", got.Frayed, want)
	}
}

// MP3s that do not say how long they are, old and new, are compared by what
// their frames tell, not by what the first bit rate lets one guess.
func TestDoubtsGuessed(t *testing.T) {
	folders := testkit.Folders(t)
	old, come := filepath.Join(folders[model.RootLibrary], "Old"), filepath.Join(folders[model.RootInbox], "New")
	for _, dir := range []string{old, come} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(old, "Fog.mp3")
	testkit.Guessed(t, file, testkit.Faded)
	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	client, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Fatal(err)
	}
	p := &Planner{folders: folders, albums: repos.NewAlbums(testkit.Database(t))}
	p.UseEars(client)
	p.UseJudge(Judge{Shortfalls: checks.Shortfalls})

	for name, c := range map[string]struct {
		old  []byte
		next []string // what ffmpeg makes the new file with
		want []model.DoubtKind
	}{
		"frayed, as FLAC":       {whole[:len(whole)-50], []string{"new.flac"}, nil},
		"whole, as FLAC":        {whole, []string{"new.flac"}, nil},
		"frayed, the same file": {whole[:len(whole)-50], []string{"-c", "copy", "-write_xing", "0", "new.mp3"}, nil},
		"the same file":         {whole, []string{"-c", "copy", "-write_xing", "0", "new.mp3"}, []model.DoubtKind{model.DoubtSame}},
		"in lesser quality":     {whole, []string{"-b:a", "64k", "new.mp3"}, []model.DoubtKind{model.DoubtWorse}},
	} {
		made := c.next[len(c.next)-1]
		args := append([]string{"-v", "error", "-y", "-i", file}, c.next[:len(c.next)-1]...)
		if err := os.WriteFile(file, whole, 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(ffmpeg.Program, append(args, filepath.Join(come, made))...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		if err := os.WriteFile(file, c.old, 0o644); err != nil {
			t.Fatal(err)
		}
		found, err := scan.AsFound(folders, model.Place{Root: model.RootInbox, Rel: "New"})
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(found.Tracks, func(t model.Track) bool { return filepath.Base(t.Place.Rel) == made })
		wish := plan.Wish{Track: found.Tracks[at], Tags: map[string][]string{model.TagTitle: {"Fog"}}}

		doubts, err := p.doubtsOf(context.Background(), "New", "Old", []plan.Wish{wish})
		var got []model.DoubtKind
		for _, doubt := range doubts {
			if doubt.Kind != model.DoubtUnmeasured { // nothing measures the highs here
				got = append(got, doubt.Kind)
			}
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}
