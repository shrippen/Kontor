package model

// NameKind is what a spelling is of (T-04).
type NameKind string

const (
	NameArtist NameKind = "artist"
	NameGenre  NameKind = "genre"
)

// Spelling is one way a name is written in the library.
type Spelling struct {
	Name    string
	Albums  int
	Tracks  int
	Folders []string // the albums that have it
	// Sort is the one sort name the files give it, "" for none or several.
	Sort string
}

// SpellingGroup is names that seem to mean the same.
type SpellingGroup struct {
	Kind      NameKind
	Spellings []Spelling // most albums first
	IDs       []string   // the MusicBrainz artists the files name them as
}

// Names are those of the spellings.
func (g SpellingGroup) Names() []string {
	out := make([]string, len(g.Spellings))
	for i, s := range g.Spellings {
		out[i] = s.Name
	}
	return out
}

// AnswersRelease is the service under which kept releases of MusicBrainz are
// stored (A-14); raise the number when they are read differently.
const AnswersRelease = "musicbrainz release 2"
