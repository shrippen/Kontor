// Package paths computes where a track belongs from its tags and the
// owner's rules (kontor.yaml). Pure. No rule is built in.
package paths

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// LongestName is what Linux takes for the name of a file, in bytes.
const LongestName = 255

var (
	// ErrTags means the tags give no path: one is missing or gives no name.
	ErrTags = errors.New("tags give no path")
	// ErrRule means the rules in the settings make no sense.
	ErrRule = errors.New("path rule")
)

const (
	// defaultMaxName is beets' limit for a name in bytes. File systems allow
	// 255; maxMaxName leaves room for the prefix of half written files.
	defaultMaxName = 200
	maxMaxName     = 240
)

// Rules are the owner's path rules, checked and ready to use.
type Rules struct {
	words   vocabulary
	set     settings.Paths
	rules   []rule
	replace []replacement
	maxName int
}

type rule struct {
	when  map[string]string // field: text it must contain, in small letters
	parts []nodes           // one per folder, the file name last
}

type replacement struct {
	find *regexp.Regexp
	put  string
}

// New checks the rules of the music, so a typing error shows at the start and
// not in the middle of an import.
func New(set settings.Paths) (*Rules, error) { return newRules(set, albums) }

// NewBooks is New for the rules of a library of audiobooks: they name the
// fields of a book.
func NewBooks(set settings.Paths) (*Rules, error) { return newRules(set, books) }

func newRules(set settings.Paths, words vocabulary) (*Rules, error) {
	out := &Rules{words: words, set: set, maxName: set.MaxName}
	if out.maxName == 0 {
		out.maxName = defaultMaxName
	}
	if out.maxName < 0 || out.maxName > maxMaxName {
		return nil, fmt.Errorf("%w: max_name must be 1 to %d", ErrRule, maxMaxName)
	}

	if err := checkReplace(set.Replace); err != nil {
		return nil, err
	}
	for _, r := range set.Replace {
		find, err := regexp.Compile(r.Find)
		if err != nil {
			return nil, fmt.Errorf("%w: replace: %w", ErrRule, err)
		}
		if strings.Contains(r.Put, "/") {
			return nil, fmt.Errorf("%w: replace %q puts in a /", ErrRule, r.Find)
		}
		out.replace = append(out.replace, replacement{find: find, put: r.Put})
	}

	for i, r := range set.Rules {
		compiled, err := compile(r, words)
		if err != nil {
			return nil, fmt.Errorf("%w %d (%s): %w", ErrRule, i+1, r.Path, err)
		}
		out.rules = append(out.rules, compiled)
	}
	return out, checkOrder(out.rules)
}

// checkOrder wants exactly one rule without a condition, at the end: the
// first rule that fits counts.
func checkOrder(rules []rule) error {
	for i, r := range rules {
		isLast := i == len(rules)-1
		if isLast != (len(r.when) == 0) {
			return fmt.Errorf("%w %d: the last rule, and only the last, has no \"when\"", ErrRule, i+1)
		}
	}
	if len(rules) == 0 {
		return fmt.Errorf("%w: paths.rules is empty, see kontor.example.yaml", ErrRule)
	}
	return nil
}

func compile(set settings.PathRule, words vocabulary) (rule, error) {
	if len(set.Path) > maxPath {
		return rule{}, fmt.Errorf("the path is too long: more than %d bytes", maxPath)
	}
	out := rule{when: map[string]string{}}
	for name, text := range set.When {
		if _, ok := words.fields[name]; !ok {
			return rule{}, fmt.Errorf("unknown field %s", name)
		}
		if text == "" {
			return rule{}, fmt.Errorf("%s: what should it contain?", name)
		}
		out.when[name] = strings.ToLower(text)
	}

	for _, part := range strings.Split(set.Path, "/") {
		if strings.TrimSpace(part) == "" {
			return rule{}, errors.New("a folder without a name")
		}
		parsed, err := parse(part, words)
		if err != nil {
			return rule{}, err
		}
		out.parts = append(out.parts, parsed)
	}
	if len(out.parts) < 2 {
		return rule{}, errors.New("an album needs a folder: folder/file")
	}
	return out, nil
}

// Settings returns what the rules were made from.
func (r *Rules) Settings() settings.Paths { return r.set }

// Track returns the path below the library, e.g. for ext ".flac", as if
// no other album were there (%aunique gives nothing).
func (r *Rules) Track(tags model.Tags, ext string) (string, error) {
	return r.TrackAmong(tags, ext, nil, "")
}

// TrackAmong is Track among the albums of a catalogue; self is the
// album's own folder there, "" for one not in it.
func (r *Rules) TrackAmong(tags model.Tags, ext string, among *Catalogue, self string) (string, error) {
	track, _, err := r.TrackBy(tags, ext, among, self)
	return track, err
}

// TrackBy is TrackAmong that also tells which rule did it: its number from 1,
// or 0 when the tags lack what every rule needs.
func (r *Rules) TrackBy(tags model.Tags, ext string, among *Catalogue, self string) (string, int, error) {
	have := r.words.read(tags)
	for _, need := range r.words.needs {
		if have[need] == "" {
			return "", 0, fmt.Errorf("%w: %s", ErrTags, need)
		}
	}

	for i, rule := range r.rules {
		if rule.fits(have) {
			track, err := r.build(rule, scope{have: have, among: among, self: self}, ext)
			return track, i + 1, err
		}
	}
	return "", 0, fmt.Errorf("%w: none fits", ErrRule)
}

// Condition is the "when" of rule n (from 1), e.g. "comp: 1"; "" without one.
func (r *Rules) Condition(n int) string { return r.rules[n-1].condition() }

// Count is the number of rules.
func (r *Rules) Count() int { return len(r.rules) }

// ShadowedBy names the earlier rule that takes every track rule n (from 1)
// would fit, or 0: each of its conditions is met where that of n is. One without
// a condition before the end is refused by New.
func (r *Rules) ShadowedBy(n int) int {
	for i, earlier := range r.rules[:n-1] {
		if earlier.covers(r.rules[n-1]) {
			return i + 1
		}
	}
	return 0
}

// Special names the album's special rule and the folder the general rule
// would give it: when is that rule's condition, e.g. "albumtypes:
// soundtrack", and general the path of the last rule. Both are "" when
// the general rule fits anyway.
func (r *Rules) Special(tags model.Tags, ext string, among *Catalogue, self string) (when, general string, err error) {
	have := r.words.read(tags)
	last := r.rules[len(r.rules)-1]
	for _, rule := range r.rules {
		if !rule.fits(have) {
			continue
		}
		if len(rule.when) == 0 {
			return "", "", nil
		}
		general, err = r.build(last, scope{have: have, among: among, self: self}, ext)
		return rule.condition(), general, err
	}
	return "", "", nil
}

// condition writes the rule's "when" as in the settings, sorted by field:
// "albumtypes: soundtrack, comp: 1".
func (r rule) condition() string {
	parts := make([]string, 0, len(r.when))
	for _, name := range slices.Sorted(maps.Keys(r.when)) {
		parts = append(parts, name+": "+r.when[name])
	}
	return strings.Join(parts, ", ")
}

func (r rule) fits(have values) bool {
	for name, text := range r.when {
		if !strings.Contains(strings.ToLower(have[name]), text) {
			return false
		}
	}
	return true
}

// covers says whether the rule fits wherever other does: "genre: pop" covers
// "genre: pop rock, comp: 1".
func (r rule) covers(other rule) bool {
	for name, text := range r.when {
		if narrower, ok := other.when[name]; !ok || !strings.Contains(narrower, text) {
			return false
		}
	}
	return true
}

func (r *Rules) build(rule rule, s scope, ext string) (string, error) {
	names := make([]string, len(rule.parts))
	for i, part := range rule.parts {
		extension := ""
		if i == len(rule.parts)-1 {
			extension = ext
		}

		name := r.clean(part.text(s), extension)
		if name == extension || name == "." || name == ".." {
			return "", fmt.Errorf("%w: a folder or file without a name", ErrTags)
		}
		names[i] = name
	}
	return path.Join(names...), nil
}

// partsSep stands between the two parts of Name.
const partsSep = " - "

// Name is the name of one folder made of two parts, by the same
// replacements as the rules' paths; end is put after it. Of a name too long
// the first part is cut, the second only to half of what a name may have.
//
//	Name("Mix", "AC/DC", " (2)") -> "Mix - AC_DC (2)"
func (r *Rules) Name(first, second, end string) string {
	first, second = strings.ReplaceAll(first, "/", "_"), strings.ReplaceAll(second, "/", "_")
	whole := r.replaced(first + partsSep + second)
	if len(whole)+len(end) <= r.maxName {
		return whole + end
	}
	if len(second) > r.maxName/2 {
		second = cut(second, r.maxName/2)
	}
	return r.clean(first, partsSep+r.replaced(second)+end)
}

// Folder is the folder the rules' replacements make of a name: "AC/DC" ->
// "AC_DC".
func (r *Rules) Folder(name string) string {
	return r.clean(strings.ReplaceAll(name, "/", "_"), "")
}

// clean turns one name into what may lie on disk. A cut can leave a space
// or dot at the end, so the replacements run again after it.
func (r *Rules) clean(name, ext string) string {
	name = r.replaced(name)
	if len(name)+len(ext) > r.maxName {
		name = r.replaced(cut(name, r.maxName-len(ext)))
	}
	return name + ext
}

// replaced runs the replacements. Each may make the name longer, so it is cut
// to what none needs before the next one.
func (r *Rules) replaced(s string) string {
	s = cut(s, maxWorking)
	for _, each := range r.replace {
		s = cut(each.find.ReplaceAllString(s, each.put), maxWorking)
	}
	return s
}

// cut shortens s to at most n bytes without splitting a character.
func cut(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
