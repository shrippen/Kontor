package paths

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/settings"
)

func rulesWith(replace ...settings.Replacement) settings.Paths {
	return settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$title"}}, Replace: replace}
}

// Rules that each make a name ten times as long end up in no memory.
func TestReplacedStaysShort(t *testing.T) {
	var all []settings.Replacement
	for range 5 {
		all = append(all, settings.Replacement{Find: ".", Put: strings.Repeat("a", 10)})
	}
	rules, err := New(rulesWith(all...))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(rules.replaced("0123456789")); got > 1024 {
		t.Errorf("a name of 10 bytes became %d", got)
	}
}

// Short patterns can stand for programs of any size.
func TestRulesRefuseBig(t *testing.T) {
	many := make([]settings.Replacement, 101)
	for i := range many {
		many[i] = settings.Replacement{Find: "x", Put: "y"}
	}
	half := settings.Replacement{Find: "(abcde){30}", Put: ""}
	longPath := rulesWith()
	longPath.Rules[0].Path = "$albumartist/" + strings.Repeat("x", 5000)

	var inStar strings.Builder
	for first := 'a'; first <= 'w'; first++ {
		inStar.WriteString(string(first) + strings.Repeat("x", 20) + "|")
	}

	for name, set := range map[string]settings.Paths{
		"repeated":      rulesWith(settings.Replacement{Find: "(" + strings.Repeat("abc", 100) + "){1000}"}),
		"together":      rulesWith(half, half),
		"slow":          rulesWith(settings.Replacement{Find: ".{0,990}.{0,990}.{0,990}Z|.", Put: "a"}),
		"deep":          {Rules: []settings.PathRule{{Path: strings.Repeat("a/", 20) + "$title"}}},
		"still slow":    rulesWith(settings.Replacement{Find: ".{0,160}.{0,160}.{0,160}Z|.", Put: "a"}),
		"in a star":     rulesWith(settings.Replacement{Find: "(" + inStar.String() + "x)*Z|."}),
		"behind a star": rulesWith(settings.Replacement{Find: ".*" + strings.Repeat("a", 400) + "Z|."}),
		"long":          rulesWith(settings.Replacement{Find: strings.Repeat("a", 1001)}),
		"put":           rulesWith(settings.Replacement{Find: "a", Put: strings.Repeat("b", 256)}),
		"many":          rulesWith(many...),
		"path":          longPath,
	} {
		if _, err := New(set); !errors.Is(err, ErrRule) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := New(rulesWith(settings.Replacement{Find: "x{20}"}, settings.Replacement{Find: `^\.{1,40}|[\x00-\x1f]|\pL+?$`, Put: "_"})); err != nil {
		t.Errorf("rules of a usual size: %v", err)
	}
}

// The builder takes rules apart and shows each block: short texts may stand for
// any number of them.
func TestReadRulesRefusesBig(t *testing.T) {
	const head = "rules:\n  - &r "
	var unique strings.Builder
	for i := range 20 {
		unique.WriteString("%aunique{album" + strings.Repeat(" title", i) + "}")
	}
	conditions := make([]string, 30)
	for i := range conditions {
		conditions[i] = strings.Repeat("a", i+1) + ": b"
	}
	for name, text := range map[string]string{
		"nested":     head + "{path: '" + strings.Repeat("%if{", 2000) + "'}\n",
		"blocks":     head + "{path: '" + strings.Repeat("$year", 800) + "/a'}\n" + strings.Repeat("  - *r\n", 10),
		"rules":      head + "{path: a/b}\n" + strings.Repeat("  - *r\n", 200),
		"tables":     head + "{path: '" + unique.String() + "/a'}\n",
		"conditions": head + "{when: {" + strings.Join(conditions, ", ") + "}, path: a/b}\n",
	} {
		if _, err := ReadRules(text, model.MusicWords); !errors.Is(err, ErrRule) {
			t.Errorf("%s: read: %v", name, err)
		}
		if _, err := WriteRules(text, []model.RuleBlocks{{From: -1, Path: "a/c"}}, model.MusicWords); !errors.Is(err, ErrRule) {
			t.Errorf("%s: written: %v", name, err)
		}
	}

	big := make([]model.RuleBlocks, 200)
	for i := range big {
		big[i] = model.RuleBlocks{From: -1, Path: "a/b"}
	}
	if _, err := WriteRules("rules: [{path: a/b}]\n", big, model.MusicWords); !errors.Is(err, ErrRule) {
		t.Errorf("as many from the builder: %v", err)
	}
}

// Each list of fields %aunique compares by is a table of all albums: a catalogue
// keeps few of them, also over many previews.
func TestCatalogueKeepsFew(t *testing.T) {
	among := NewCatalogue()
	among.Add("a", model.Tags{"ALBUM": {"x"}, "TITLE": {"y"}})
	names := []string{"album", "title", "year", "label", "media", "country"}
	for i := range 200 {
		among.like([]string{names[i%6], names[i/6%6], names[i/36%6]}, values{}, "")
	}
	if got := len(among.groups); got > 16 {
		t.Errorf("%d tables are kept", got)
	}
}

// A field named again tells no more albums apart, so a table holds it once.
func TestCatalogueFieldOnce(t *testing.T) {
	among := NewCatalogue()
	among.Add("a", model.Tags{"ALBUM": {"x"}, "TITLE": {"a title"}})
	have := values{"album": "x", "title": "a title"}
	if got := among.like(strings.Fields(strings.Repeat("title album ", 300)), have, ""); len(got) != 2 {
		t.Errorf("%d albums are alike", len(got))
	}
	for _, groups := range among.groups {
		for id := range groups {
			if len(id) > 20 {
				t.Errorf("an album is kept under %d bytes", len(id))
			}
		}
	}
}

// Words of a tag are no fields, even where a rule takes them for some.
func TestCatalogueFieldsAlone(t *testing.T) {
	among := NewCatalogue()
	among.Add("a", model.Tags{"ALBUM": {"x"}})
	var words []string
	for i := range 1000 {
		words = append(words, fmt.Sprint("word", i))
	}
	among.like(append(words, "album"), values{"album": "x"}, "")
	for _, groups := range among.groups {
		for id := range groups {
			if len(id) > 20 {
				t.Errorf("an album is kept under %d bytes", len(id))
			}
		}
	}
}

// Plain words cost next to nothing, however many.
func TestRulesTakeWords(t *testing.T) {
	var words []settings.Replacement
	for range 50 {
		words = append(words, settings.Replacement{Find: `(?i) \(Anniversary Edition\)`})
	}
	if _, err := New(rulesWith(words...)); err != nil {
		t.Error(err)
	}
}

// An album in folders as many and as long as rules allow, with a pattern as slow
// as they allow: no run over a library takes days.
func TestAlbumInTime(t *testing.T) {
	longer := settings.Replacement{Find: "^", Put: strings.Repeat("a", LongestName)}
	rules, err := New(settings.Paths{Rules: []settings.PathRule{{Path: strings.Repeat("a/", 15) + "$title"}},
		Replace: []settings.Replacement{longer, longer, {Find: ".{0,45}.{0,45}.{0,45}Z|.", Put: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Now()
	if _, err := rules.Track(Invented(model.ExampleKinds[0]), ".flac"); err != nil {
		t.Fatal(err)
	}
	took := time.Since(begun)
	t.Log(took)
	if took > time.Minute { // below a second without the race detector
		t.Errorf("one album took %v", took)
	}
}

// The slowest pattern that is taken, on the longest name.
func TestReplacedInTime(t *testing.T) {
	rules, err := New(rulesWith(settings.Replacement{Find: ".{0,45}.{0,45}.{0,45}Z|.", Put: "a"}))
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Now()
	rules.replaced(strings.Repeat("a", 100_000))
	if took := time.Since(begun); took > time.Minute {
		t.Errorf("one name took %v", took)
	}
}

// A folder too long to be a name is not taken apart.
func TestBlocksLong(t *testing.T) {
	line := strings.Repeat("$$", 3000)
	if got := Blocks(line, model.MusicWords)[0]; len(got) != 1 || got[0].Kind != model.BlockRaw || got[0].Raw != line {
		t.Errorf("%d blocks, the first %q", len(got), got[0].Kind)
	}
}
