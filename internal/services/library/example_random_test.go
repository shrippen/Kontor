package library

import (
	"fmt"
	"math/rand/v2"
	"path"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// composed is a name whose umlaut can also be written as two characters.
const composed = "Bj\u00f6"

// variousArtists is the album artist of a sampler.
const variousArtists = "Various Artists"

// samplersWanted is how many albums the rule for samplers must place in the
// trials, so that it is tried at all.
const samplersWanted = 20

// exampleRules are path rules with what makes one album's folder depend on
// more than its own tags.
var exampleRules = []string{
	"rules: [{path: $albumartist/$album/$title}]",
	"rules: [{path: '$albumartist/$year $album/$title'}]",
	"rules: [{path: '$albumartist/$year%aunique{albumartist year,album}/$title'}]",
	"rules: [{path: '$albumartist/$album%aunique{}/$title'}]",
	"rules: [{path: $albumartist/$title}]",
	"rules: [{path: '$albumartist/$album/$disc$track $title'}]",
	"rules: [{when: {comp: '1'}, path: Sampler/$album/$title}, {path: $albumartist/$album/$title}]",
	"rules: [{path: $albumartist/$album/$title}]\nreplace: [{find: '[?*]', put: _}]",
}

// randomLibrary is a few albums out of few names, so that they meet: some
// where a rule wants them, some not to be looked into or read.
func randomLibrary(t *testing.T, r *rand.Rand) *repos.Albums {
	t.Helper()
	pick := func(from ...string) string { return from[r.IntN(len(from))] }
	albums := repos.NewAlbums(testkit.Database(t))
	var entries []model.Entry
	var folders []string
	used := map[string]bool{}
	for i := range 1 + r.IntN(6) {
		artist, title := pick("Ann", "Bo", "Ann?", "Ann*", composed, variousArtists), pick("Fog", "Fog?", "Fog*", "Sea", "2001", composed)
		tags := model.Tags{"ALBUM": {title}, "ALBUMARTIST": {artist}, "TITLE": {pick("A", "B")}, "DATE": {pick("2001", "2002", "")},
			"COMPILATION": {pick("", "", "1")}, "DISCNUMBER": {pick("1", "2")}, "TRACKNUMBER": {"1"}}
		folder := pick(artist+"/"+title, artist+"/2001 "+title, artist+"/2001", artist, "new/"+fmt.Sprint(i), planned(t, pick(exampleRules...), tags))
		if r.IntN(3) == 0 {
			folder = norm.NFD.String(folder) // as macOS writes an umlaut
		}
		if folder == "." || folder == "" || used[folder] {
			folder = "other/" + fmt.Sprint(i)
		}
		used[folder] = true
		track := model.Track{Tags: tags}
		if r.IntN(8) == 0 {
			track = model.Track{Problem: "broken"}
		}
		entries = append(entries, model.Entry{Album: model.Album{Folder: folder, Artist: artist, Title: title, Tracks: 1},
			Tracks: []model.TrackRow{{Name: "1.flac", Track: track}}})
		folders = append(folders, folder)
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	if r.IntN(3) == 0 {
		shut := pick(folders...)
		if r.IntN(2) == 0 {
			shut = pick("Ann/Fog", "Bo/2001 Sea", "Ann", "Sampler", "Ann/2001 Fog")
		}
		if err := albums.SetShut(model.Shut{shut}); err != nil {
			t.Fatal(err)
		}
	}
	return albums
}

func planned(t *testing.T, text string, tags model.Tags) string {
	t.Helper()
	rules, err := rulesOf(text)
	if err != nil {
		t.Fatal(err)
	}
	to, err := place(rules, first{folder: "x", name: "1.flac", tags: tags}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return to.dir
}

// The example never says otherwise than the trial it stands over, nor, for
// the rules in use, than the maintenance.
func TestExampleAgrees(t *testing.T) {
	samplers := 0
	for seed := range uint64(600) {
		r := rand.New(rand.NewPCG(seed, 1))
		albums := randomLibrary(t, r)
		inUse, text := exampleRules[r.IntN(len(exampleRules))], exampleRules[r.IntN(len(exampleRules))]
		if r.IntN(2) == 0 {
			text = inUse
		}
		set, err := settings.ReadPaths(inUse)
		if err != nil {
			t.Fatal(err)
		}
		rules, err := paths.New(set)
		if err != nil {
			t.Fatal(err)
		}
		s := New(albums, repos.NewMark(testkit.Database(t)), nil, rules)
		if why := disagreement(t, s, inUse, text); why != "" {
			folders, _ := albums.Folders()
			t.Fatalf("seed %d, %q in use, %q tried, albums %q: %s", seed, inUse, text, folders, why)
		}
		samplers += sampled(t, s, text)
	}
	if samplers < samplersWanted {
		t.Errorf("the rule for samplers placed %d albums", samplers)
	}
}

// sampled counts the albums the rules in text want among the samplers.
func sampled(t *testing.T, s *Service, text string) int {
	t.Helper()
	rules, err := rulesOf(text)
	if err != nil {
		t.Fatal(err)
	}
	firsts, among, err := s.firstTracks()
	if err != nil {
		t.Fatal(err)
	}

	n := 0
	for _, f := range firsts {
		to, err := place(rules, f, among)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(to.dir, "Sampler/") {
			n++
		}
	}
	return n
}

// disagreement is what the example of text says against the trial or the
// maintenance, or "".
func disagreement(t *testing.T, s *Service, inUse, text string) string {
	t.Helper()
	trial, err := s.Try(text)
	if err != nil {
		t.Fatal(err)
	}
	example, err := s.Example(text)
	if err != nil {
		t.Fatal(err)
	}
	if example != trial.Example {
		return fmt.Sprintf("opened %+v, tried %+v", example, trial.Example)
	}
	moves := example.Folder != "" && example.New != example.Folder && !example.Clash
	if why := againstList(t, s, trial.Moves, example, moves); why != "" {
		return why
	}
	if inUse != text {
		return ""
	}
	return against(t, s, example, moves)
}

// againstList compares the example with the moves listed below it.
func againstList(t *testing.T, s *Service, listed []Move, example Example, moves bool) string {
	t.Helper()
	for _, m := range listed {
		if m.New != m.Folder && norm.NFC.String(m.Folder) == norm.NFC.String(m.New) {
			return fmt.Sprintf("listed a move to where it is: %+v", m)
		}
		if m.Folder == example.Folder && (m.New != example.New || m.Clash != example.Clash) {
			return fmt.Sprintf("example %+v, listed %+v", example, m)
		}
		if m.New != "" && m.New != m.Folder && !m.Clash && !moves && !shutAway(t, s, m.Folder) {
			return fmt.Sprintf("%+v moves, the example is %+v", m, example)
		}
	}
	return ""
}

func shutAway(t *testing.T, s *Service, folder string) bool {
	t.Helper()
	shut, err := s.albums.Shut()
	if err != nil {
		t.Fatal(err)
	}
	return shut.Set().Touches(folder)
}

// against compares the example of the rules in use with the maintenance.
func against(t *testing.T, s *Service, example Example, moves bool) string {
	t.Helper()
	if err := s.want(); err != nil {
		t.Fatal(err)
	}
	hints, err := s.Hints()
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[string]string{}
	for _, h := range hints {
		if h.Kind == model.HintFolder || h.Kind == model.HintCase || h.Kind == model.HintRule {
			wanted[h.Card.Folder] = h.Want
		}
	}
	to, proposed := wanted[example.Folder]
	switch {
	case moves && to != example.New:
		return fmt.Sprintf("example %+v, the maintenance proposes %q", example, to)
	case !moves && proposed && norm.NFC.String(path.Clean(to)) != example.Folder:
		return fmt.Sprintf("example %+v, the maintenance moves it to %q", example, to)
	case !moves && len(wanted) > 0:
		return fmt.Sprintf("the maintenance proposes %v, the example is %+v", wanted, example)
	}
	return ""
}
