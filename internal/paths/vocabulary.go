package paths

import (
	"maps"
	"slices"

	"kontor/internal/model"
)

// quick are the fields the builder offers first, in this order.
var quick = map[model.PathWords][]string{
	model.MusicWords: {"albumartist", "artist", "album", "year", "disc", "track", "title"},
	model.BookWords:  {"author", "title", "series", "part", "year", "narrator"},
}

// Field is a name a rule may use, with its value for a made-up album or book.
type Field struct {
	Name    string
	Quick   bool // offered first
	Example string
}

// Fields lists the fields of a vocabulary, the quick ones first, the rest by
// name.
func Fields(of model.PathWords) []Field {
	words := wordsOf(of)
	kind := model.ExampleSoundtrack
	if of == model.BookWords {
		kind = model.ExampleSeries
	}
	values := words.read(Invented(kind))

	rest := slices.DeleteFunc(slices.Sorted(maps.Keys(words.fields)), func(name string) bool { return slices.Contains(quick[of], name) })
	var out []Field
	for _, name := range append(slices.Clone(quick[of]), rest...) {
		out = append(out, Field{Name: name, Quick: slices.Contains(quick[of], name), Example: values[name]})
	}
	return out
}

// Functions lists the functions of a vocabulary by name.
func Functions(of model.PathWords) []string { return slices.Sorted(maps.Keys(wordsOf(of).functions)) }
