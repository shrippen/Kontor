package library

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"sync"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
)

// The builder of the path rules: a section of kontor.yaml taken apart, changed
// and put together again, with what its rules do to one album of each kind.
// Unlike Try it does not place every album, as that takes too long for a key
// press: see pickSample and rivalsOf.
//
//	text, changed rules ─► Build ─► new text, rules as blocks, examples

// askSample is the job that picks the albums of the builder.
const askSample jobs.Kind = "sample"

// maxRivals bounds the albums asked whether they want the folder of an
// example too.
const maxRivals = 50

// PathField is a field a rule may name.
type PathField = paths.Field

// BuiltRule is a rule of the builder with what is wrong with it.
type BuiltRule struct {
	model.RuleBlocks
	Wrong string          // why the rule does not work, or ""
	Lines []string        // why each folder cannot be read, or ""
	Used  map[string]bool // the fields its conditions name
	Free  string          // for a further condition; "" when none is left
}

// Built is a section as the builder shows it.
type Built struct {
	Words    model.PathWords
	Text     string // of the section, with the changes
	Unread   string // why it is no list of rules; then there are none
	Wrong    string // why the rules do not work together
	Kept     string // why rules that work were not changed
	Refused  bool   // the changed rules are not in the text
	Rules    []BuiltRule
	Examples []Example
	Counting bool // the examples are not there yet
	Fields   []PathField
	Funcs    []string
}

// Build takes the section in text apart, after putting the changed rules into
// it; nil changes nothing. What is wrong is told in Built, not as an error.
func (s *Service) Build(words model.PathWords, text string, changed []model.RuleBlocks) (Built, error) {
	out := Built{Words: words, Text: text, Fields: paths.Fields(words), Funcs: paths.Functions(words)}

	err := out.put(changed)
	var rules []model.RuleBlocks
	if err == nil {
		rules, err = paths.ReadRules(out.Text, words)
	}
	if err != nil {
		out.Unread = err.Error()
		return out, nil
	}

	flawed := false
	for _, rule := range rules {
		built := BuiltRule{RuleBlocks: rule, Lines: paths.LineFlaws(rule.Path, words)}
		built.Used, built.Free = conditionFields(words, rule.When, out.Fields)
		if err := paths.CheckRule(paths.RuleOf(rule, words), words); err != nil {
			built.Wrong, flawed = err.Error(), true
		}
		out.Rules = append(out.Rules, built)
	}
	if flawed || out.Wrong != "" {
		return out, nil
	}

	checked, err := checkedRules(words, out.Text)
	if err != nil {
		out.Wrong = err.Error()
		return out, nil
	}
	out.Examples, err = s.preview(words, checked)
	if errors.Is(err, ErrCounting) {
		out.Counting, err = true, nil
	}
	return out, err
}

// BlockAt tells where the block at rule, line and place is once the rules were
// written and read again; -1 if it is gone.
func (*Service) BlockAt(words model.PathWords, rules []model.RuleBlocks, at [3]int) int {
	rule, line := at[0], at[1]
	if rule < 0 || rule >= len(rules) || line < 0 || line >= len(rules[rule].Levels) {
		return -1
	}
	return paths.PlaceOf(rules[rule].Levels[line], at[2], words)
}

// put writes changed rules into the text. Rules that are refused leave it as it
// is and are said in Wrong, a text the builder cannot change in Kept.
func (b *Built) put(changed []model.RuleBlocks) error {
	if changed == nil {
		return nil
	}
	text, err := paths.WriteRules(b.Text, changed, b.Words)
	if errors.Is(err, paths.ErrMerge) {
		b.Kept, b.Refused = err.Error(), true
		return nil
	}
	if errors.Is(err, paths.ErrRule) {
		b.Wrong, b.Refused = err.Error(), true
		return nil
	}
	if err != nil {
		return err
	}
	b.Text = text
	return nil
}

// conditionFields are the fields conditions use, and the one a further
// condition starts with.
func conditionFields(words model.PathWords, when []model.PathCondition, fields []PathField) (map[string]bool, string) {
	used := map[string]bool{}
	for _, c := range when {
		used[c.Field] = true
	}
	preferred := "albumtypes"
	if words == model.BookWords {
		preferred = "inseries"
	}
	if !used[preferred] {
		return used, preferred
	}
	for _, field := range fields {
		if !used[field.Name] {
			return used, field.Name
		}
	}
	return used, ""
}

// checkedRules are the rules of the text, of the music or of books.
func checkedRules(words model.PathWords, text string) (*paths.Rules, error) {
	if words == model.MusicWords {
		return rulesOf(text)
	}
	set, err := settings.ReadPaths(text)
	if err != nil {
		return nil, err
	}
	return paths.NewBooks(set)
}

// preview is what the rules do to one album of each kind; of audiobooks the
// made-up ones.
func (s *Service) preview(words model.PathWords, rules *paths.Rules) ([]Example, error) {
	if words == model.BookWords {
		return inventedBooks(rules)
	}
	picked, err := s.shown.samples.Get(s.shown.queue, s.shown.beat, askSample, "", s.pickSample)
	if err != nil {
		return nil, err
	}
	return picked.placed(rules)
}

func inventedBooks(rules *paths.Rules) ([]Example, error) {
	var out []Example
	for _, kind := range model.BookKinds {
		tags := paths.Invented(kind)
		to, err := place(rules, first{name: "1.m4b", tags: tags}, nil)
		if err != nil {
			return nil, err
		}
		e := exampleOf(rules, kind, "", to, nil, model.ShutSet{})
		e.Title, e.Artist = tags[model.TagAlbum][0], tags[model.TagArtist][0]
		out = append(out, e)
	}
	return out, nil
}

// sample is an album of each kind of the library, the others %aunique
// compares them with, and what tells whether a folder is taken.
type sample struct {
	mu     sync.Mutex // Catalogue keeps what it compared
	among  *paths.Catalogue
	albums map[model.ExampleKind]first
	rivals map[model.ExampleKind][]first // see rivalsOf
	names  map[string]Example            // by folder
	used   users                         // the folders with an album
	hidden model.ShutSet
}

// pickSample picks the album of each kind taken in last among those today's
// rules place. The page of the rules picks among those the other rules place:
// that would be a search through the library on every key press.
func (s *Service) pickSample() (*sample, error) {
	firsts, among, err := s.firstTracks()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(firsts, func(a, b first) int { return cmp.Compare(a.folder, b.folder) })
	added, err := s.albums.Added()
	if err != nil {
		return nil, err
	}
	shut, err := s.albums.Shut()
	if err != nil {
		return nil, err
	}
	hidden := shut.Set()

	folders, err := s.albums.Folders()
	if err != nil {
		return nil, err
	}

	latest, err := latestOfKind(firsts, added, func(i int) (bool, error) {
		to, err := place(s.rules, firsts[i], among)
		return to.dir != "" && !hidden.Touches(firsts[i].folder), err
	})
	if err != nil {
		return nil, err
	}
	out := &sample{among: among, albums: map[model.ExampleKind]first{}, rivals: map[model.ExampleKind][]first{}, names: map[string]Example{}, used: usersOf(folders), hidden: hidden}
	shown := slices.Collect(maps.Values(latest))
	for kind, i := range latest {
		out.albums[kind], out.rivals[kind] = firsts[i], rivalsOf(firsts, i, shown)
	}
	err = s.albums.Names(func(folder, artist, title string) {
		out.names[folder] = Example{Artist: artist, Title: title}
	})
	return out, err
}

// rivalsOf are the albums asked whether they want the same folder as that at i:
// the other examples, then those of the same title, then of the same album
// artist, maxRivals at most. So no warning does not mean free: what others want,
// and those beyond maxRivals, only the page of the rules tells, which places all.
func rivalsOf(firsts []first, i int, shown []int) []first {
	var out, titled, by []first
	own := firsts[i].tags
	for j, f := range firsts {
		if j == i {
			continue
		}
		if slices.Contains(shown, j) {
			out = append(out, f)
			continue
		}
		if slices.Equal(f.tags[model.TagAlbum], own[model.TagAlbum]) {
			titled = append(titled, f)
			continue
		}
		if slices.Equal(f.tags[model.TagAlbumArtist], own[model.TagAlbumArtist]) {
			by = append(by, f)
		}
	}
	out = slices.Concat(out, titled, by)
	return out[:min(len(out), maxRivals)]
}

// wanting counts for the folder f would go to the album in it and those that
// want it, up to the first rival.
func (p *sample) wanting(rules *paths.Rules, f first, to spot, rivals []first) (users, error) {
	form := model.FolderForm(to.dir)
	out := users{form: p.used[form]}
	out.want(f.folder, to.dir)
	for _, rival := range rivals {
		if out.clash(f.folder, to.dir) || to.dir == f.folder {
			break
		}
		theirs, err := place(rules, rival, p.among)
		if err != nil {
			return nil, err
		}
		out.want(rival.folder, theirs.dir)
	}
	return out, nil
}

// placed is where rules want the albums of the sample.
func (p *sample) placed(rules *paths.Rules) ([]Example, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var out []Example
	for _, kind := range model.ExampleKinds {
		f, ok := p.albums[kind]
		if !ok {
			made, err := invented(rules, kind, p.among)
			if err != nil {
				return nil, err
			}
			out = append(out, made)
			continue
		}
		to, err := place(rules, f, p.among)
		if err != nil {
			return nil, err
		}
		taken, err := p.wanting(rules, f, to, p.rivals[kind])
		if err != nil {
			return nil, err
		}
		e := exampleOf(rules, kind, f.folder, to, taken, p.hidden)
		e.Artist, e.Title = p.names[f.folder].Artist, p.names[f.folder].Title
		out = append(out, e)
	}
	return out, nil
}
