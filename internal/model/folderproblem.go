package model

// ProblemKind says what kind of problem an inbox folder has. It is stored: the
// words of a problem may change, its kind may not.
type ProblemKind string

const (
	ProblemNone ProblemKind = ""
	// ProblemOther is told by its Text alone, e.g. "no audio files".
	ProblemOther ProblemKind = "other"

	// Work on the album that failed; Text says why.
	ProblemImport  ProblemKind = "import"
	ProblemPreview ProblemKind = "preview"
	ProblemMove    ProblemKind = "move"
	ProblemDelete  ProblemKind = "delete"
	ProblemSplit   ProblemKind = "split"
	// ProblemNamesake is a preview refused as another album of the name came
	// into its folder since: a new one gets what tells them apart.
	ProblemNamesake ProblemKind = "namesake"

	// ProblemNameless is a folder MusicBrainz cannot be asked for.
	ProblemNameless ProblemKind = "nameless"
	// ProblemOdd is a pipe, socket or device: File.
	ProblemOdd ProblemKind = "odd"
	// ProblemShut is a folder nobody may look into: File is its path.
	ProblemShut ProblemKind = "shut"
	// ProblemUnfit is a File that writing would lose a tag of: Text.
	ProblemUnfit ProblemKind = "unfit"
	// ProblemEnding is a misnamed File that keeps its name and takes no tags;
	// Text is its format.
	ProblemEnding ProblemKind = "ending"
	// ProblemOutdated is a preview made before, which would write into a
	// misnamed File.
	ProblemOutdated ProblemKind = "outdated"

	// What an import left behind: what the library has already, what the owner
	// said does not belong to the album (E-08), or after completing an album
	// both.
	ProblemLeft     ProblemKind = "left"
	ProblemLeftOut  ProblemKind = "leftout"
	ProblemLeftJoin ProblemKind = "leftjoin"
)

// FolderProblem is why an inbox folder does not go on; the zero value is none.
type FolderProblem struct {
	Kind ProblemKind
	File string // the file or folder it is about, for the kinds that name one
	Text string // what the kind says more of
}

// Any says whether there is a problem.
func (p FolderProblem) Any() bool { return p.Kind != ProblemNone }

// Names is the File of a problem of this kind, "" for any other.
func (p FolderProblem) Names(kind ProblemKind) string {
	if p.Kind != kind {
		return ""
	}
	return p.File
}

// Attempted says whether it is one of work tried on the album, not of its
// search, nor why a pass left it, nor what an import left behind.
func (p FolderProblem) Attempted() bool {
	switch p.Kind {
	case ProblemImport, ProblemPreview, ProblemMove, ProblemDelete, ProblemSplit, ProblemNamesake:
		return true
	}
	return false
}

// String is the problem in words, for the log, the API and the page; "" for
// none. No kind is told by them, but keep them: a preview that waits for its
// retry knows its row by these words, and the page finds its own by them.
func (p FolderProblem) String() string {
	switch p.Kind {
	case ProblemNone, ProblemOther:
		return p.Text
	case ProblemNamesake:
		return "import: another album took this folder meanwhile; a new preview adds what tells them apart"
	case ProblemNameless:
		return "the tags name no album or no artist"
	case ProblemOdd:
		return "no ordinary file: " + p.File
	case ProblemShut:
		return "no right to look into " + p.File
	case ProblemUnfit:
		return "a tag would be lost: " + p.File + "/" + p.Text
	case ProblemEnding:
		return "keeps its ending: " + p.Text + "/" + p.File
	case ProblemOutdated:
		return "the preview is out of date: " + p.File
	case ProblemLeft:
		return "import: these files stayed behind, the library has them already"
	case ProblemLeftOut:
		return "import: these files stayed behind, you left them out of the album"
	case ProblemLeftJoin:
		return "import: these files stayed behind, you left them out or the library has them"
	}
	return string(p.Kind) + ": " + p.Text
}
