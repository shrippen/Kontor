package paths

import (
	"fmt"
	"regexp/syntax"
	"strings"

	"kontor/internal/settings"
)

// A short rule can ask for any amount of memory or time: "(…){1000}", ten
// replacements that each put ten letters for one, or an alias that repeats a
// rule. These limits are far above what names need.
const (
	maxRules      = 100
	maxConditions = 20     // of a rule
	maxFolders    = 16     // of a path
	maxPath       = 4096   // bytes of a path, as Linux takes for a whole one
	maxAllPaths   = 16_384 // bytes of all paths and conditions

	maxUnique = 8 // lists of fields %aunique compares by, each a table of all albums

	// A pattern may look at the whole name from each letter on, so its time
	// grows with steps x length x length: these keep a path to a second or two.
	maxWorking  = 512 // bytes of a name before the replacements
	maxPatterns = 300 // steps of all patterns together, see counter

	maxReplace = 100  // replacements
	maxFind    = 1000 // bytes of a pattern
)

// checkSize refuses more or longer rules than anybody writes, before they are
// taken apart.
func checkSize(rules []settings.PathRule) error {
	if len(rules) > maxRules {
		return fmt.Errorf("%w: too many rules: more than %d", ErrRule, maxRules)
	}

	all, unique := 0, map[string]bool{}
	for i, r := range rules {
		if len(r.Path) > maxPath || strings.Count(r.Path, levelSep) >= maxFolders {
			return fmt.Errorf("%w %d: the path is too long: more than %d bytes or %d folders", ErrRule, i+1, maxPath, maxFolders)
		}
		if len(r.When) > maxConditions {
			return fmt.Errorf("%w %d: too many conditions: more than %d", ErrRule, i+1, maxConditions)
		}
		for _, call := range strings.Split(r.Path, uniqueCall)[1:] {
			keys, _, _ := strings.Cut(call, ",")
			unique[keys] = true
		}
		all += len(r.Path)
		for field, text := range r.When {
			all += len(field) + len(text)
		}
	}
	if all > maxAllPaths {
		return fmt.Errorf("%w: the rules are too long: more than %d bytes", ErrRule, maxAllPaths)
	}
	if len(unique) > maxUnique {
		return fmt.Errorf("%w: too many kinds of %%aunique: more than %d", ErrRule, maxUnique)
	}
	return nil
}

// checkReplace refuses replacements whose patterns are too large, each or
// together (maxPatterns, in steps of the compiled program).
func checkReplace(all []settings.Replacement) error {
	if len(all) > maxReplace {
		return fmt.Errorf("%w: replace is too long: more than %d entries", ErrRule, maxReplace)
	}

	steps := 0
	for _, r := range all {
		if len(r.Find) > maxFind || len(r.Put) > LongestName {
			return fmt.Errorf("%w: replace: an entry is too long: find takes %d bytes, put %d", ErrRule, maxFind, LongestName)
		}
		parsed, err := syntax.Parse(r.Find, syntax.Perl)
		if err != nil {
			return fmt.Errorf("%w: replace: %w", ErrRule, err)
		}
		if steps += new(counter).steps(parsed); steps > maxPatterns {
			return fmt.Errorf("%w: replace: the patterns are too large", ErrRule)
		}
	}
	return nil
}

// counter counts about how many steps of a pattern may be at work at once, with
// its repetitions written out, as compiling does: "(ab){3}" -> 12 with one for
// the bracket and one for the repetition. Text counts from the first repetition
// on, which starts it again and again: "abc.*" -> 2, ".*abc" -> 5. Before that
// each try has one step only.
type counter struct {
	repeats bool // a repetition has begun
}

func (c *counter) steps(re *syntax.Regexp) int {
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		c.repeats = true
	case syntax.OpLiteral:
		if c.repeats {
			return len(re.Rune)
		}
		return 0
	}

	all := 1
	for _, sub := range re.Sub {
		all += c.steps(sub)
	}
	if re.Op == syntax.OpRepeat {
		all *= max(re.Min, re.Max, 1)
	}
	return all
}
