package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// meter says of every file the same, but of one by its name.
type meter struct {
	all    model.Loudness
	byName map[string]model.Loudness
}

func (m meter) Measure(ctx context.Context, file string) (model.Loudness, error) {
	if own, ok := m.byName[filepath.Base(file)]; ok {
		return own, ctx.Err()
	}
	return m.all, ctx.Err()
}

// loud is -14.46 dB from the reference.
var loud = model.Loudness{LUFS: -8.54, Peak: 0.90208, Blocks: 10}

// broken is a meter for which the second track does not decode.
var broken = meter{all: loud, byName: map[string]model.Loudness{"track 2.flac": {Unknown: true}}}

// loudApp is an app whose inbox measures with m, with these tag rules.
func loudApp(t *testing.T, folders files.Folders, m inbox.Meter, tags plan.TagRules) *app {
	t.Helper()
	config(t, folders, false)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	rules.Tags = tags
	a.inbox = inbox.New(folders, nil, nil, a.changes, repos.NewMatches(a.db), repos.NewAlbums(a.db), rules, a.queue)
	if m != nil {
		a.inbox.UseMeter(m)
	}
	return a
}

// tagsBelow reads the tags of the audio files below dir, by file name.
func tagsBelow(t *testing.T, dir, ext string) map[string]model.Tags {
	t.Helper()
	out := map[string]model.Tags{}
	for name := range testkit.Tree(t, dir) {
		if filepath.Ext(name) != ext {
			continue
		}
		tags, err := scan.Tags(name)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(name)] = tags
	}
	return out
}

func wantTags(t *testing.T, tags model.Tags, want map[string]string) {
	t.Helper()
	for name, value := range want {
		if got := strings.Join(tags[name], ";"); got != value {
			t.Errorf("%s is %q, want %q", name, got, value)
		}
	}
}

func TestImportLoudness(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	a := loudApp(t, folders, meter{all: loud}, plan.TagRules{})
	before := testkit.Tree(t, folders[model.RootInbox])

	id := importAlbum(t, a)
	got := tagsBelow(t, folders[model.RootLibrary], ".flac")
	if len(got) != 2 {
		t.Fatalf("%d tracks", len(got))
	}
	for _, tags := range got {
		wantTags(t, tags, map[string]string{model.TagTrackGain: "-14.46 dB", model.TagTrackPeak: "0.902080",
			model.TagAlbumGain: "-14.46 dB", model.TagAlbumPeak: "0.902080"})
	}

	if _, err := a.changes.Undo(id); err != nil {
		t.Fatal(err)
	}
	after := testkit.Tree(t, folders[model.RootInbox])
	if !maps.Equal(before, after) || len(tagsBelow(t, folders[model.RootLibrary], ".flac")) != 0 {
		t.Error("undo leaves another tree")
	}
}

// Opus gets the gains of R128, not ReplayGain.
func TestImportLoudnessOpus(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".opus", 2)
	a := loudApp(t, folders, meter{all: loud}, plan.TagRules{})

	importAlbum(t, a)
	got := tagsBelow(t, folders[model.RootLibrary], ".opus")
	if len(got) != 2 {
		t.Fatalf("%d tracks", len(got))
	}
	for _, tags := range got {
		wantTags(t, tags, map[string]string{model.TagTrackGainR128: "-3702", model.TagAlbumGainR128: "-3702", model.TagTrackGain: ""})
	}
}

// Silence gets no tags.
func TestImportLoudnessSilent(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	a := loudApp(t, folders, meter{all: model.Loudness{LUFS: -70}}, plan.TagRules{})

	importAlbum(t, a)
	for _, tags := range tagsBelow(t, folders[model.RootLibrary], ".flac") {
		wantTags(t, tags, map[string]string{model.TagTrackGain: "", model.TagAlbumGain: ""})
	}
}

// The owner's rules count for loudness too; a bootleg gets it, and keeps
// its other tags though the rules remove the comment.
func TestImportLoudnessRules(t *testing.T) {
	rules, err := plan.NewTagRules(settings.Tags{Keep: []string{model.TagTrackGain}, Ignore: []string{model.TagTrackPeak}, Remove: []string{"COMMENT", model.TagAlbumPeak}})
	if err != nil {
		t.Fatal(err)
	}
	for folder, comment := range map[string]string{"new album": "", "bootleg/new album": "keep me"} {
		folders := testkit.Folders(t)
		testkit.Album(t, folders, folder, ".flac", 1)
		file := filepath.Join(folders[model.RootInbox], folder, "track 1.flac")
		tags, err := scan.Tags(file)
		if err != nil {
			t.Fatal(err)
		}
		tags[model.TagTrackGain], tags[model.TagAlbumPeak] = []string{"+1.00 dB"}, []string{"0.5"}
		testkit.Audio(t, file, tags)

		a := loudApp(t, folders, meter{all: loud}, rules)
		found, err := a.inbox.Preview(context.Background(), folder, "", model.OriginOwner)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.changes.Apply(found.Change.ID); err != nil {
			t.Fatal(err)
		}
		for _, got := range tagsBelow(t, folders[model.RootLibrary], ".flac") {
			wantTags(t, got, map[string]string{model.TagTrackGain: "+1.00 dB", model.TagTrackPeak: "",
				model.TagAlbumGain: "-14.46 dB", model.TagAlbumPeak: "", "COMMENT": comment})
		}
	}
}

// A track that does not decode gets no loudness and the album no values of
// its own; auto imports it all the same.
func TestImportUnknownLoudness(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	a.inbox.UseMeter(broken)
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	loudTracks := 0
	got := tagsBelow(t, folders[model.RootLibrary], ".flac")
	for name, tags := range got {
		if len(tags[model.TagAlbumGain]) != 0 {
			t.Errorf("%s has values of the album: %v", name, tags)
		}
		if len(tags[model.TagTrackGain]) != 0 {
			loudTracks++
		}
	}
	if len(got) < 2 || loudTracks != len(got)-1 {
		t.Errorf("%d tracks, %d with loudness", len(got), loudTracks)
	}
}

// stopped is a meter whose program is killed, as when memory runs out.
type stopped struct{}

func (stopped) Measure(context.Context, string) (model.Loudness, error) {
	return model.Loudness{}, ffmpeg.ErrStopped
}

// A killed ffmpeg says nothing about the folder: auto tries again later.
func TestImportMeterStopped(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	a.inbox.UseMeter(stopped{})
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, matches)["auto/new album"].Problem; got != "" {
		t.Errorf("problem %q", got)
	}

	a.inbox.UseMeter(meter{all: loud})
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if got := tagsBelow(t, folders[model.RootLibrary], ".flac"); len(got) == 0 {
		t.Error("not imported at the next pass")
	}
}

func TestImportLoudnessCancel(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 6)
	a := loudApp(t, folders, meter{all: loud}, plan.TagRules{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := a.inbox.Preview(ctx, "new album", "", model.OriginOwner); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}

// The settings are on without a line in kontor.yaml; without the programs
// the import goes on without their tags.
func TestLoudnessWithoutFFmpeg(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	config(t, folders, false)
	file := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(text), "loudness: false\ntempo: false\nkey: false\n", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if !a.set.Loudness || !a.set.Tempo || !a.set.Key {
		t.Error("loudness, tempo or key is off by default")
	}

	importAlbum(t, a)
	got := tagsBelow(t, folders[model.RootLibrary], ".flac")
	if len(got) != 2 {
		t.Fatalf("%d tracks", len(got))
	}
	for _, tags := range got {
		wantTags(t, tags, map[string]string{model.TagTrackGain: ""})
	}
}
