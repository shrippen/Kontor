package prepare

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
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
