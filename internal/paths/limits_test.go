package paths

import (
	"errors"
	"strings"
	"testing"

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
	if got := len(rules.replaced("0123456789")); got > 8192 {
		t.Errorf("a name of 10 bytes became %d", got)
	}
}

// Short patterns can stand for programs of any size.
func TestRulesRefuseBig(t *testing.T) {
	many := make([]settings.Replacement, 101)
	for i := range many {
		many[i] = settings.Replacement{Find: "x", Put: "y"}
	}
	half := settings.Replacement{Find: "(abcdefgh){900}", Put: ""}
	longPath := rulesWith()
	longPath.Rules[0].Path = "$albumartist/" + strings.Repeat("x", 5000)

	for name, set := range map[string]settings.Paths{
		"repeated": rulesWith(settings.Replacement{Find: "(" + strings.Repeat("abc", 100) + "){1000}"}),
		"together": rulesWith(half, half),
		"long":     rulesWith(settings.Replacement{Find: strings.Repeat("a", 1001)}),
		"put":      rulesWith(settings.Replacement{Find: "a", Put: strings.Repeat("b", 256)}),
		"many":     rulesWith(many...),
		"path":     longPath,
	} {
		if _, err := New(set); !errors.Is(err, ErrRule) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := New(rulesWith(settings.Replacement{Find: "x{500}"}, settings.Replacement{Find: `^\.{1,200}|[\x00-\x1f]|\pL+?$`, Put: "_"})); err != nil {
		t.Errorf("rules of a usual size: %v", err)
	}
}

// A folder too long to be a name is not taken apart.
func TestBlocksLong(t *testing.T) {
	line := strings.Repeat("$$", 3000)
	if got := Blocks(line, model.MusicWords)[0]; len(got) != 1 || got[0].Kind != model.BlockRaw || got[0].Raw != line {
		t.Errorf("%d blocks, the first %q", len(got), got[0].Kind)
	}
}
