package paths

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// examplePaths are all "path:" values of kontor.example.yaml, those of the
// audiobooks, which are commented out, too.
func examplePaths(t testing.TB) map[model.PathWords][]string {
	t.Helper()
	data, err := os.ReadFile("../../kontor.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := map[model.PathWords][]string{}
	for line := range strings.SplitSeq(string(data), "\n") {
		words := model.MusicWords
		if strings.HasPrefix(line, "#") {
			words = model.BookWords
		}
		_, value, ok := strings.Cut(line, "path: '")
		if !ok {
			continue
		}
		var path string
		if err := yaml.Unmarshal([]byte("'"+value[:strings.LastIndex(value, "'")]+"'"), &path); err != nil {
			t.Fatal(err)
		}
		out[words] = append(out[words], path)
	}
	if len(out[model.MusicWords]) == 0 || len(out[model.BookWords]) == 0 {
		t.Fatal("no rules in kontor.example.yaml:", out)
	}
	return out
}

var awkward = []string{
	"a/b", "$$x/$%y", "$$album", "${album}x/$title", "%if{$albumdisambig, [%title{$albumdisambig}]}",
	"%if{year,[$year] }$album%aunique{}", "%if{$albumartist=artist, $artist -} $title", "a$,b$}c, d}",
	"%upper{%left{$albumartist,1}}/%left{$albumartist,1}", "%if{$year,$year - ,none}", "%if{0,$album}",
	"%if{$year,a$$b$,c}/%if{x,%lower{$artist}!}", "%aunique{albumartist album,year,()}", "$nonsense/%if{$year", "", "//",
}

// What is taken apart goes back together byte for byte, the rules of the
// example settings, odd ones and wrong ones.
func TestBlocksRoundTrip(t *testing.T) {
	all := examplePaths(t)
	all[model.MusicWords] = append(all[model.MusicWords], awkward...)
	for words, list := range all {
		for _, path := range list {
			if got := JoinBlocks(Blocks(path, words), words); got != path {
				t.Errorf("%s: %q became %q", words, path, got)
			}
		}
	}
}

// Without their sources the blocks give the same paths.
func TestBlocksMeanTheSame(t *testing.T) {
	all := examplePaths(t)
	all[model.MusicWords] = append(all[model.MusicWords], awkward...)
	for words, list := range all {
		for _, path := range list {
			if CheckRule(settings.PathRule{Path: path + "/x"}, words) != nil {
				continue
			}
			lines := Blocks(path, words)
			forgetSources(lines)
			rebuilt := JoinBlocks(lines, words)
			if want, got := made(t, words, path), made(t, words, rebuilt); want != got {
				t.Errorf("%s: %q -> %q: %q, want %q", words, path, rebuilt, got, want)
			}
		}
	}
}

func forgetSources(lines [][]model.PathBlock) {
	for _, line := range lines {
		for i := range line {
			if line[i].Kind != model.BlockRaw {
				line[i].Raw = ""
			}
		}
	}
}

// made is what a path gives for the made-up albums.
func made(t *testing.T, words model.PathWords, path string) string {
	t.Helper()
	var out []string
	for _, kind := range []model.ExampleKind{model.ExampleSoundtrack, model.ExampleSeries, model.ExampleBook} {
		for _, part := range strings.Split(path, "/") {
			parsed, err := parse(part, wordsOf(words))
			if err != nil {
				t.Fatal(path, err)
			}
			out = append(out, parsed.text(scope{have: wordsOf(words).read(Invented(kind))}))
		}
	}
	return strings.Join(out, "|")
}

func TestBlockKinds(t *testing.T) {
	field := func(name string) model.PathBlock { return model.PathBlock{Kind: model.BlockField, Field: name} }
	known := func(name, before, after string, shape model.BlockCase) model.PathBlock {
		return model.PathBlock{Kind: model.BlockField, Field: name, Case: shape, Cond: model.CondKnown, Before: before, After: after}
	}
	for path, want := range map[string][]model.PathBlock{
		"$disc.$track": {field("disc"), {Kind: model.BlockText, Text: "."}, field("track")},
		"%if{$albumdisambig, [%title{$albumdisambig}]}": {known("albumdisambig", " [", "]", model.CaseTitle)},
		"%if{year,[$year] }":                            {{Kind: model.BlockField, Field: "year", Cond: "year", Before: "[", After: "] "}},
		"%upper{$album}":                                {{Kind: model.BlockField, Field: "album", Case: model.CaseUpper}},
		"%left{$album,1}":                               {{Kind: model.BlockField, Field: "album", Case: model.CaseLeft, Count: "1"}},
		"%aunique{album,year,[]}":                       {{Kind: model.BlockUnique, Args: []string{"album", "year", "[]"}}},
		"a$$b":                                          {{Kind: model.BlockText, Text: "a$b"}},
		"%if{$albumartist=artist, $artist -}":           {{Kind: model.BlockRaw}},
		"%if{$year,a,b}":                                {{Kind: model.BlockRaw}},
		"%if{$year,$album}":                             {{Kind: model.BlockRaw}},
		"%upper{a $album}":                              {{Kind: model.BlockRaw}},
		"$nonsense x":                                   {{Kind: model.BlockRaw}},
	} {
		got := Blocks(path, model.MusicWords)[0]
		for i := range got {
			got[i].Raw = ""
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, want %+v", path, got, want)
		}
	}
}

// Changed blocks are written anew: braces where a name would grow, special
// characters escaped, no "/" inside a line.
func TestJoinChanged(t *testing.T) {
	lines := [][]model.PathBlock{{
		{Kind: model.BlockField, Field: "album", Raw: "$album"},
		{Kind: model.BlockText, Text: "x $ % , } /"},
		{Kind: model.BlockField, Field: "year", Cond: model.CondKnown, Before: " (", After: ", a}"},
	}, {
		{Kind: model.BlockField, Field: "title", Case: model.CaseUpper, Raw: "$title"},
		{Kind: model.BlockUnique, Args: []string{"album", "", ""}},
	}}
	const want = "${album}x $$ $% , } %if{$year, ($year$, a$}}/%upper{$title}%aunique{album}"
	if got := JoinBlocks(lines, model.MusicWords); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// Books name other fields.
func TestBookBlocks(t *testing.T) {
	const path = "$author/%if{$haspart,Band $part - }$title%if{$narrator, {$narrator$}}/$title"
	lines := Blocks(path, model.BookWords)
	if got := JoinBlocks(lines, model.BookWords); got != path {
		t.Error(got)
	}
	if lines[1][0].Kind != model.BlockRaw || lines[1][2].Field != "narrator" || lines[1][2].Before != " {" {
		t.Errorf("%+v", lines[1])
	}
	if Blocks("$albumartist", model.BookWords)[0][0].Kind != model.BlockRaw {
		t.Error("a field of the music in a book")
	}
}

func TestFields(t *testing.T) {
	for _, words := range []model.PathWords{model.MusicWords, model.BookWords} {
		fields := Fields(words)
		if len(fields) != len(wordsOf(words).fields) || !slices.ContainsFunc(fields, func(f Field) bool { return f.Quick && f.Example != "" }) {
			t.Error(words, fields)
		}
	}
}

func FuzzBlocks(f *testing.F) {
	for _, list := range examplePaths(f) {
		for _, path := range list {
			f.Add(path)
		}
	}
	for _, path := range awkward {
		f.Add(path)
	}
	f.Fuzz(func(t *testing.T, path string) {
		for _, words := range []model.PathWords{model.MusicWords, model.BookWords} {
			if got := JoinBlocks(Blocks(path, words), words); got != path {
				t.Errorf("%s: %q became %q", words, path, got)
			}
			keepsArgs(t, words, path)
		}
	})
}

// keepsArgs changes the keys of each %aunique of a path: the other arguments
// stay.
func keepsArgs(t *testing.T, words model.PathWords, path string) {
	t.Helper()
	for _, line := range Blocks(path, words) {
		for _, was := range line {
			if was.Kind != model.BlockUnique {
				continue
			}
			changed := was
			changed.Args = append([]string{"album"}, was.Args[1:]...)
			got := Blocks(source(changed, wordsOf(words)), words)[0]
			if len(got) != 1 || got[0].Brackets != was.Brackets || argOr(got[0].Args, 1, "") != argOr(was.Args, 1, "") || argOr(got[0].Args, 2, "") != argOr(was.Args, 2, "") {
				t.Errorf("%q: %+v became %+v", path, was, got)
			}
		}
	}
}

// An empty third argument of %aunique means no brackets and stays one when the
// block is changed; without it there are the default ones.
func TestUniqueNoBrackets(t *testing.T) {
	lines := Blocks("%aunique{album,year,}", model.MusicWords)
	lines[0][0].Args[0] = "albumartist"
	if got, want := JoinBlocks(lines, model.MusicWords), "%aunique{albumartist,year,}"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// Joining takes time by the number of blocks, not its square.
func TestSpeedJoin(t *testing.T) {
	const blocks, budget = 8000, time.Second
	line := make([]model.PathBlock, blocks)
	for i := range line {
		line[i] = model.PathBlock{Kind: model.BlockField, Field: "album"}
	}
	start := time.Now()
	JoinBlocks([][]model.PathBlock{line}, model.MusicWords)
	if took := time.Since(start); took > budget {
		t.Errorf("%d blocks took %v, more than %v", blocks, took, budget)
	}
}

// Where a block is once the line is read anew.
func TestPlaceOf(t *testing.T) {
	text := func(s string) model.PathBlock { return model.PathBlock{Kind: model.BlockText, Text: s} }
	raw := func(s string) model.PathBlock { return model.PathBlock{Kind: model.BlockRaw, Raw: s} }
	field := model.PathBlock{Kind: model.BlockField, Field: "album"}
	year := model.PathBlock{Kind: model.BlockField, Field: "year"}
	for name, c := range map[string]struct {
		line     []model.PathBlock
		at, want int
	}{
		"as it was":       {[]model.PathBlock{text("a"), field}, 1, 1},
		"after an empty":  {[]model.PathBlock{text(""), field}, 1, 0},
		"gone itself":     {[]model.PathBlock{text(""), field}, 0, -1},
		"after two":       {[]model.PathBlock{raw("$year - "), field}, 1, 2},
		"text after text": {[]model.PathBlock{field, text("a"), text("b")}, 2, 1},
		"past the texts":  {[]model.PathBlock{text("a"), raw(""), text("b"), field}, 3, 1},
		"unreadable line": {[]model.PathBlock{field, raw("%if{")}, 1, 0},
		"its own field":   {[]model.PathBlock{field, {Kind: model.BlockField, Field: "year", Before: "[", After: "] "}}, 1, 2},
		"joined to text":  {[]model.PathBlock{text("a"), {Kind: model.BlockField, Field: "year", Before: "["}}, 1, 1},
		"ends in a $":     {[]model.PathBlock{year, raw("$"), {Kind: model.BlockField, Field: "year", Cond: model.CondKnown}}, 2, 2},
		"gone into a $":   {[]model.PathBlock{field, raw("$"), field}, 2, -1},
		"half typed":      {[]model.PathBlock{text("x"), {Kind: model.BlockField, Field: "genre"}, raw("$"), {Kind: model.BlockField, Field: "disc"}}, 3, -1},
		"not there":       {[]model.PathBlock{field}, 1, -1},
	} {
		if got := PlaceOf(c.line, c.at, model.MusicWords); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
