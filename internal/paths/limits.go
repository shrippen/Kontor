package paths

import (
	"fmt"
	"regexp/syntax"

	"kontor/internal/settings"
)

// A short rule can ask for any amount of memory: "(…){1000}", or ten
// replacements that each put ten letters for one. These are far above what
// names need.
const (
	maxPath     = 4096 // bytes of a rule's path, as Linux takes for a whole one
	maxWorking  = 4096 // bytes of a name between two replacements
	maxReplace  = 100  // replacements
	maxFind     = 1000 // bytes of a pattern
	maxPatterns = 10_000
)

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
		if steps += stepsOf(parsed); steps > maxPatterns {
			return fmt.Errorf("%w: replace: the patterns are too large", ErrRule)
		}
	}
	return nil
}

// stepsOf is about how many steps a pattern has once its repetitions are
// written out, as compiling does: "(ab){3}" -> 12.
func stepsOf(re *syntax.Regexp) int {
	steps := 1 + len(re.Rune)
	if re.Op == syntax.OpCharClass {
		steps = 1 // one step, whatever it takes
	}
	for _, sub := range re.Sub {
		steps += stepsOf(sub)
	}
	if re.Op == syntax.OpRepeat {
		steps *= max(re.Min, re.Max, 1)
	}
	return steps
}
