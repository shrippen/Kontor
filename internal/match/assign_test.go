package match

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

func titled(t model.Track, title string) model.Track {
	t.Tags["TITLE"] = []string{title}
	return t
}

// release has tracks of these lengths, numbered from 1.
func release(titles []string, seconds ...int) (out []model.ReleaseTrack) {
	for i, s := range seconds {
		out = append(out, model.ReleaseTrack{Length: time.Duration(s) * time.Second,
			Tags: model.Tags{"TITLE": {titles[i]}, "DISCNUMBER": {"1"}, "TRACKNUMBER": {fmt.Sprint(i + 1)}}})
	}
	return out
}

func TestAssign(t *testing.T) {
	names := []string{"Harbour", "Open Sea"}
	numbered := []model.Track{track("a", "", "1", 100), track("b", "", "2", 200)}
	bare := []model.Track{track("a", "", "", 100), track("b", "", "", 200)}
	same := func(numberA, numberB string) []model.Track {
		return []model.Track{track("a", "", numberA, 100), track("b", "", numberB, 100)}
	}
	swapped := func(numberA, numberB string) []model.Track {
		tracks := same(numberA, numberB)
		return []model.Track{titled(tracks[0], "Open Sea"), titled(tracks[1], "The Harbour")}
	}
	right := same("", "")
	right = []model.Track{titled(right[0], "The Harbour"), titled(right[1], "Open sea!")}

	called := func(numberA, titleA, numberB, titleB string) []model.Track {
		tracks := same(numberA, numberB)
		return []model.Track{titled(tracks[0], titleA), titled(tracks[1], titleB)}
	}
	discs := []model.Track{track("CD1/01", "", "1", 100), track("CD2/01", "", "1", 200)}
	twoDiscs := release(names, 100, 200)
	twoDiscs[1].Tags["DISCNUMBER"], twoDiscs[1].Tags["TRACKNUMBER"] = []string{"2"}, []string{"1"}

	// "bare, titles swapped" now fits: Assign finds each file's track.
	for name, c := range map[string]struct {
		tracks  []model.Track
		release []model.ReleaseTrack
		want    error
	}{
		"fits":                                        {numbered, release(names, 103, 198), nil},
		"other lengths":                               {numbered, release(names, 200, 100), errOrder},
		"numbered, no lengths":                        {numbered, release(names, 0, 0), nil},
		"bare, lengths fit":                           {bare, release(names, 100, 200), nil},
		"bare, no lengths":                            {bare, release(names, 0, 0), errOrder},
		"bare, lengths alike":                         {same("", ""), release(names, 100, 102), errOrder},
		"bare, titles fit":                            {right, release(names, 100, 102), nil},
		"bare, titles swapped":                        {swapped("", ""), release(names, 100, 100), nil},
		"numbered, titles swapped":                    {swapped("1", "2"), release(names, 100, 100), errOrder},
		"other numbers":                               {same("5", "9"), release(names, 100, 100), errOrder},
		"other disc":                                  {[]model.Track{track("a", "2", "1", 100)}, release(names, 100), errOrder},
		"a bit like another":                          {[]model.Track{titled(track("a", "", "1", 100), "Sea view"), titled(track("b", "", "2", 100), "Open Sea")}, release(names, 100, 100), nil},
		"unknown titles":                              {[]model.Track{titled(track("a", "", "1", 100), "港"), titled(track("b", "", "2", 100), "海")}, release(names, 100, 100), nil},
		"swapped with addition":                       {called("1", "Open Sea (2011 Remaster)", "2", "Harbour (2011 Remaster)"), release(names, 100, 100), errOrder},
		"swapped with artist":                         {called("1", "Test Duo - Open Sea", "2", "Test Duo - Harbour"), release(names, 100, 100), errOrder},
		"right with addition":                         {called("1", "Harbour (2011 Remaster)", "2", "Open Sea - Live at Sea"), release(names, 100, 100), nil},
		"bare with addition":                          {called("", "Harbour (2011 Remaster)", "", "02 Open Sea"), release(names, 100, 100), nil},
		"one title in the other":                      {called("1", "Sea (Remaster)", "2", "Open Sea (Remaster)"), release([]string{"Sea", "Open Sea"}, 100, 100), nil},
		"the other way round":                         {called("1", "Open Sea (Remaster)", "2", "Sea (Remaster)"), release([]string{"Sea", "Open Sea"}, 100, 100), errOrder},
		"longer title wins":                           {called("1", "Open Sea (Remaster)", "2", "?"), release([]string{"Sea", "Open Sea"}, 100, 100), errOrder},
		"shorter than the release":                    {called("1", "Open Sea", "2", "Harbour"), release([]string{"Harbour (live in Oslo)", "Open Sea (live in Oslo)"}, 100, 100), errOrder},
		"discs without number":                        {discs, twoDiscs, nil},
		"version swapped: Harbour (demo)":             {called("1", "Harbour (demo)", "2", "Harbour"), release([]string{"Harbour", "Harbour (demo)"}, 100, 100), errOrder},
		"version swapped, no lengths: Harbour (demo)": {called("1", "Harbour (demo)", "2", "Harbour"), release([]string{"Harbour", "Harbour (demo)"}, 0, 0), errOrder},
		"version swapped: Harbour (instrumental)":     {called("1", "Harbour (instrumental)", "2", "Harbour"), release([]string{"Harbour", "Harbour (instrumental)"}, 100, 100), errOrder},
		"version swapped, no lengths: Harbour (instrumental)": {called("1", "Harbour (instrumental)", "2", "Harbour"), release([]string{"Harbour", "Harbour (instrumental)"}, 0, 0), errOrder},
		"version swapped: Harbour (reprise)":                  {called("1", "Harbour (reprise)", "2", "Harbour"), release([]string{"Harbour", "Harbour (reprise)"}, 100, 100), errOrder},
		"version swapped, no lengths: Harbour (reprise)":      {called("1", "Harbour (reprise)", "2", "Harbour"), release([]string{"Harbour", "Harbour (reprise)"}, 0, 0), errOrder},
		"version swapped: Harbour (mono)":                     {called("1", "Harbour (mono)", "2", "Harbour"), release([]string{"Harbour", "Harbour (mono)"}, 100, 100), errOrder},
		"version swapped, no lengths: Harbour (mono)":         {called("1", "Harbour (mono)", "2", "Harbour"), release([]string{"Harbour", "Harbour (mono)"}, 0, 0), errOrder},
		"version swapped: Harbour (Remix)":                    {called("1", "Harbour (Remix)", "2", "Harbour"), release([]string{"Harbour", "Harbour (Remix)"}, 100, 100), errOrder},
		"version swapped, no lengths: Harbour (Remix)":        {called("1", "Harbour (Remix)", "2", "Harbour"), release([]string{"Harbour", "Harbour (Remix)"}, 0, 0), errOrder},
		"demo with year swapped":                              {called("1", "Harbour [1994 Demo]", "2", "Harbour"), release([]string{"Harbour", "Harbour (demo)"}, 100, 100), errOrder},
		"parts swapped":                                       {called("1", "Harbour Part 2", "2", "Harbour Part 1"), release([]string{"Harbour Part 1", "Harbour Part 2"}, 100, 100), errOrder},
		"swapped: Seasons":                                    {called("1", "Seasons", "2", "Sea"), release([]string{"Sea", "Seasons"}, 100, 100), errOrder},
		"swapped: Lovers":                                     {called("1", "Lovers", "2", "Love"), release([]string{"Love", "Lovers"}, 100, 100), errOrder},
		"swapped: 港インスト":                                      {called("1", "港インスト", "2", "港"), release([]string{"港", "港インスト"}, 100, 100), errOrder},
		"swapped: Harbour (With Strings)":                     {called("1", "Harbour (With Strings)", "2", "Harbour"), release([]string{"Harbour", "Harbour (With Strings)"}, 100, 100), errOrder},
		"swapped: Harbour (feat. Al)":                         {called("1", "Harbour (feat. Al)", "2", "Harbour"), release([]string{"Harbour", "Harbour (feat. Al)"}, 100, 100), errOrder},
		"swapped: Harbour (From the Film)":                    {called("1", "Harbour (From the Film)", "2", "Harbour"), release([]string{"Harbour", "Harbour (From the Film)"}, 100, 100), errOrder},
		"own tags":                                            {bare, make([]model.ReleaseTrack, 2), nil},
	} {
		if _, err := Assign(c.tracks, c.release); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Files named in playing order but with titles and lengths of a release
// that lists them otherwise: the best assignment over all files finds each
// one's track, where checking one place after the other would refuse.
func TestAssignAll(t *testing.T) {
	titles := []string{"Harbour", "Open Sea", "Fog", "Gulls"}
	files := []model.Track{
		titled(track("01", "", "", 300), "Gulls"),
		titled(track("02", "", "", 100), "The Harbour"),
		titled(track("03", "", "", 210), "Fog"),
		titled(track("04", "", "", 150), "Open Sea"),
	}
	order, err := Assign(files, release(titles, 101, 149, 212, 299))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(order); got != "[1 3 2 0]" {
		t.Errorf("order %s, want [1 3 2 0]", got)
	}
}

// A file the release has no place for: its length fits none, so the
// import is refused with the reason, not guessed.
func TestAssignRefuses(t *testing.T) {
	files := []model.Track{titled(track("01", "", "", 100), "Harbour"), titled(track("02", "", "", 900), "Open Sea")}
	_, err := Assign(files, release([]string{"Harbour", "Open Sea"}, 100, 200))
	if !errors.Is(err, errOrder) {
		t.Fatalf("got %v, want errOrder", err)
	}
}

// A file without a title tag goes by its name, but only in its favour: a
// name that starts with the album, here also the title track, must not
// count against the file (review of 4934da5).
func TestAssignFileNames(t *testing.T) {
	files := []model.Track{track("Open Sea - 01 - Open Sea.flac", "", "", 100), track("Open Sea - 02 - Fog.flac", "", "", 200)}
	order, err := Assign(files, release([]string{"Open Sea", "Fog"}, 100, 200))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(order); got != "[0 1]" {
		t.Errorf("order %s, want [0 1]", got)
	}

	// By name alone, with lengths alike: "02 Harbour" and "01 Fog".
	files = []model.Track{track("CD1/01 Fog.flac", "", "", 100), track("CD1/02 Harbour.flac", "", "", 100)}
	order, err = Assign(files, release([]string{"Harbour", "Fog"}, 100, 100))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(order); got != "[1 0]" {
		t.Errorf("order %s, want [1 0]", got)
	}
}

// twelve is a release of 12 tracks, each with its own title and length.
func twelve() (titles []string, seconds []int) {
	for i := range 12 {
		titles = append(titles, fmt.Sprintf("Song %c", 'A'+i*2))
		seconds = append(seconds, 100+i*20)
	}
	return titles, seconds
}

// An album that lacks tracks (E-09): each file gets its own track, the
// numbers may have gaps, and the missing tracks are NoFile.
func TestAssignLacking(t *testing.T) {
	titles, seconds := twelve()
	missing := map[int]bool{2: true, 7: true}

	var numbered, bare []model.Track
	for i := range 12 {
		if missing[i] {
			continue
		}
		numbered = append(numbered, track(fmt.Sprint("n", i), "", fmt.Sprint(i+1), seconds[i]))
		bare = append(bare, titled(track(fmt.Sprint("b", i), "", "", seconds[i]), titles[i]))
	}
	slices.Reverse(bare)

	const want = "[0 1 -1 2 3 4 5 -1 6 7 8 9]"
	for name, files := range map[string][]model.Track{"numbered, gaps": numbered, "bare, reversed": bare} {
		order, err := Assign(files, release(titles, seconds...))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "bare, reversed" {
			for i, f := range order {
				if f != NoFile {
					order[i] = len(files) - 1 - f
				}
			}
		}
		if got := fmt.Sprint(order); got != want {
			t.Errorf("%s: order %s, want %s", name, got, want)
		}
	}
}

// More files than tracks is no incomplete album: a file has no place.
func TestAssignTooMany(t *testing.T) {
	titles, seconds := twelve()
	var files []model.Track
	for i := range 12 {
		files = append(files, track(fmt.Sprint("n", i), "", fmt.Sprint(i+1), seconds[i]))
	}
	if _, err := Assign(files, release(titles[:10], seconds[:10]...)); !errors.Is(err, errOrder) {
		t.Fatalf("got %v, want errOrder", err)
	}
}

// With tracks lacking, a number alone settles nothing: the folder may be
// one CD of two, or lack a track in the middle.
func TestAssignLackingNumbers(t *testing.T) {
	titles := []string{"A1", "A2", "A3", "B1", "B2", "B3"}
	twoCDs := release(titles, 100, 200, 300, 100, 200, 300)
	for i := 3; i < 6; i++ {
		twoCDs[i].Tags["DISCNUMBER"], twoCDs[i].Tags["TRACKNUMBER"] = []string{"2"}, []string{fmt.Sprint(i - 2)}
	}
	cd2 := func(lengths ...int) (out []model.Track) {
		for i, s := range lengths {
			out = append(out, track(fmt.Sprintf("CD2/0%d", i+1), "", fmt.Sprint(i+1), s))
		}
		return out
	}
	noLengths := make([]model.ReleaseTrack, len(twoCDs))
	for i := range twoCDs {
		noLengths[i] = twoCDs[i]
		noLengths[i].Length = 0
	}
	named := cd2(100, 200, 300)
	for i := range named {
		named[i] = titled(named[i], titles[3+i])
	}

	for name, c := range map[string]struct {
		files   []model.Track
		release []model.ReleaseTrack
		want    string
	}{
		"CD 2 only, same lengths":           {cd2(100, 200, 300), twoCDs, "error"},
		"CD 2 only, no lengths":             {cd2(100, 200, 300), noLengths, "error"},
		"CD 2 only, titles":                 {named, twoCDs, "[-1 -1 -1 0 1 2]"},
		"10 of 12, gap, disc 1, no lengths": {onDisc(gapped(10), "1"), noLengths12(), "error"},
		"gap shown by the numbers":          {[]model.Track{track("x1", "", "1", 0), track("x3", "", "3", 0)}, release([]string{"Harbour", "Open Sea", "Fog"}, 0, 0, 0), "[0 -1 1]"},
		"CD 2 with disc, whole":             {onDisc(cd2(100, 200, 300), "2"), twoCDs, "[-1 -1 -1 0 1 2]"},
		"10 of 12, gap, no lengths":         {gapped(10), noLengths12(), "error"},
	} {
		order, err := Assign(c.files, c.release)
		got := fmt.Sprint(order)
		if err != nil {
			got = "error"
			if !errors.Is(err, errOrder) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// onDisc names the CD of every file.
func onDisc(files []model.Track, disc string) []model.Track {
	for _, file := range files {
		file.Tags["DISCNUMBER"] = []string{disc}
	}
	return files
}

func twelveRelease() []model.ReleaseTrack {
	titles, seconds := twelve()
	return release(titles, seconds...)
}

func noLengths12() []model.ReleaseTrack {
	out := twelveRelease()
	for i := range out {
		out[i].Length = 0
	}
	return out
}

// gapped is n files numbered 1..n without gaps, though the release has
// 12 tracks: two in the middle are missing, and the numbers do not show it.
func gapped(n int) (out []model.Track) {
	_, seconds := twelve()
	for i := range n {
		out = append(out, track(fmt.Sprint("f", i), "", fmt.Sprint(i+1), seconds[i]))
	}
	return out
}
