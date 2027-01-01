package paths

import (
	"errors"
	"strings"
	"testing"

	"kontor/internal/model"
)

const section = `paths:
  # mine
  rules:
    # soundtracks first
    - when: { albumtypes: soundtrack }
      path: 'Soundtracks/$album/$title' # short
    - path: $albumartist/$album/$title
  # how names are cleaned
  replace:
    - { find: '\.$', put: _ }
  max_name: 200
`

func TestWriteRules(t *testing.T) {
	read := func() []model.RuleBlocks {
		t.Helper()
		rules, err := ReadRules(section, model.MusicWords)
		if err != nil || len(rules) != 2 {
			t.Fatal(rules, err)
		}
		return rules
	}
	write := func(rules []model.RuleBlocks) string {
		t.Helper()
		out, err := WriteRules(section, rules, model.MusicWords)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := write(read()); got != section {
		t.Error("unchanged rules changed the text:", got)
	}

	// A new rule before the others, one changed, comments and the rest kept.
	rules := read()
	rules[1].Levels[1] = rules[1].Levels[1][:1]
	rules[1].Levels[1][0].Case = model.CaseUpper
	added := model.RuleBlocks{From: -1, When: []model.PathCondition{{Field: "comp", Has: "1"}}, Path: "Sampler/$album/$title"}
	got := write([]model.RuleBlocks{added, rules[0], rules[1]})
	for _, want := range []string{
		"paths:\n  # mine\n  rules:\n    - when: {comp: \"1\"}\n      path: 'Sampler/$album/$title'\n",
		"# soundtracks first", "path: 'Soundtracks/$album/$title' # short", "path: '$albumartist/%upper{$album}/$title'",
		"# how names are cleaned\n  replace:", "max_name: 200",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	again, err := ReadRules(got, model.MusicWords)
	if err != nil || len(again) != 3 || again[0].When[0].Has != "1" {
		t.Error(again, err)
	}

	// A condition goes away with its rule, or changes.
	rules = read()
	rules[0].When[0].Has = "live"
	if got := write(rules); !strings.Contains(got, "{albumtypes: live}") {
		t.Error(got)
	}
	if got := write(read()[1:]); strings.Contains(got, "soundtrack") {
		t.Error(got)
	}
}

// The text may come without its "paths:" line, or without any rule.
func TestWriteRulesBare(t *testing.T) {
	for _, text := range []string{"rules:\n  - path: a/$title\n", "paths:\n", ""} {
		out, err := WriteRules(text, []model.RuleBlocks{{From: -1, Path: "b/$title"}}, model.MusicWords)
		if err != nil {
			t.Fatal(text, err)
		}
		rules, err := ReadRules(out, model.MusicWords)
		if err != nil || len(rules) != 1 || rules[0].Path != "b/$title" {
			t.Error(text, out, err)
		}
	}
}

// The comment of a "when" line stays when its condition changes.
func TestWhenComment(t *testing.T) {
	const text = "paths:\n  rules:\n    - when: { comp: \"1\" } # samplers\n      path: a/$title\n    - path: b/$title\n"
	rules, err := ReadRules(text, model.MusicWords)
	if err != nil {
		t.Fatal(err)
	}
	rules[0].When[0].Has = "0"
	got, err := WriteRules(text, rules, model.MusicWords)
	if err != nil || !strings.Contains(got, "# samplers") {
		t.Error("the comment is gone:", got, err)
	}
}

// Two conditions of one field are refused, not one of them dropped.
func TestFieldTwice(t *testing.T) {
	rules, err := ReadRules(section, model.MusicWords)
	if err != nil {
		t.Fatal(err)
	}
	rules[0].When = append(rules[0].When, model.PathCondition{Field: "albumtypes"})
	if got, err := WriteRules(section, rules, model.MusicWords); err == nil {
		t.Error("one condition replaced the other:", got)
	}
}

// A changed rule leaves no alias without its anchor behind: the text stays
// readable, and a merge key is refused.
func TestSectionAnchors(t *testing.T) {
	const text = "rules:\n  - when: &w { comp: \"1\" }\n    path: a/$title\n  - when: *w\n    path: b/$title\n  - path: c/$title\n"
	rules, err := ReadRules(text, model.MusicWords)
	if err != nil {
		t.Fatal(err)
	}
	rules[0].When[0].Has = "0"
	got, err := WriteRules(text, rules, model.MusicWords)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ReadRules(got, model.MusicWords)
	if err != nil {
		t.Fatalf("%v in:\n%s", err, got)
	}
	if again[0].When[0].Has != "0" || again[1].When[0].Has != "1" {
		t.Errorf("conditions changed:\n%s", got)
	}

	const merged = "rules:\n  - &r { when: { comp: \"1\" }, path: a/$title }\n  - <<: *r\n    path: b/$title\n  - path: c/$title\n"
	rules, err = ReadRules(merged, model.MusicWords)
	if err != nil {
		t.Fatal(err)
	}
	rules[1].When = nil
	if got, err := WriteRules(merged, rules, model.MusicWords); !errors.Is(err, ErrRule) {
		t.Errorf("merge key: %v\n%s", err, got)
	}
}
