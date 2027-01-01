package prepare

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/checks"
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

// An old MP3 that does not say how long it is pairs by the length of its
// sound, not by what its first bit rate lets one guess.
func TestOldOfGuessed(t *testing.T) {
	client, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	folders := testkit.Folders(t)
	old := filepath.Join(folders[model.RootLibrary], "Ann/Old")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	whole, frayed := filepath.Join(old, "Fog.mp3"), filepath.Join(old, "Rain.mp3")
	testkit.Guessed(t, whole, testkit.Loud)
	testkit.Guessed(t, frayed, testkit.Faded)
	info, err := os.Stat(frayed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(frayed, info.Size()-50); err != nil {
		t.Fatal(err)
	}
	p := &Planner{folders: folders, albums: repos.NewAlbums(testkit.Database(t))}
	p.UseEars(client)

	got, err := p.oldOf(context.Background(), "Ann/Old")
	if err != nil {
		t.Fatal(err)
	}
	if want := []bool{false, true}; !slices.Equal(got.Frayed, want) {
		t.Errorf("frayed %v, want %v", got.Frayed, want)
	}
	var next model.AlbumCopy
	for _, title := range []string{"Fog", "Rain"} {
		next.Tracks = append(next.Tracks, model.Track{
			Tags: map[string][]string{model.TagTitle: {title}}, Length: testkit.GuessedLength, Audio: model.Audio{Codec: "flac"},
		})
	}
	next.Cuts = make([]model.Cutoff, len(next.Tracks))
	for _, doubt := range checks.Shortfalls(got, next) {
		if doubt.Kind == model.DoubtLost || doubt.Kind == model.DoubtSame {
			t.Errorf("%s %s: the old files are taken for %v and %v", doubt.Kind, doubt.Name, got.Tracks[0].Length, got.Tracks[1].Length)
		}
	}
}
