package model

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"slices"
	"strings"
	"time"
)

// ChangeKind says what asked for a change.
type ChangeKind string

const (
	ChangeImport ChangeKind = "import"
	ChangeShelve ChangeKind = "shelve" // an inbox folder moved to another lane or to the trash, or split
	ChangeEdit   ChangeKind = "edit"   // tags of an album changed where it lies
	ChangeText   ChangeKind = "text"   // a text file of a book written anew where it lies
	ChangeMove   ChangeKind = "move"   // a book moved to another folder of its library
	// ChangePicture puts pictures of an album or an artist in place (C-01, C-02, C-04).
	ChangePicture ChangeKind = "picture"
	// ChangeRemove puts an album that is there twice in the trash (Z-08).
	ChangeRemove ChangeKind = "remove"
	ChangeUndo   ChangeKind = "undo"
)

// ChangeOrigin says who asked for a change.
type ChangeOrigin string

const (
	OriginOwner ChangeOrigin = "owner" // a preview of the owner, the command line, an undo
	OriginAuto  ChangeOrigin = "auto"  // the automatic import's own try
)

// ChangeState is where a change stands:
//
//	planned ─► running ─► applied ─► undone
//	              └─► reverting ─► failed   taken back, nothing changed
//	                      └─► stuck ─► reverting (on demand)
type ChangeState string

const (
	StatePlanned   ChangeState = "planned"
	StateRunning   ChangeState = "running"
	StateReverting ChangeState = "reverting"
	StateApplied   ChangeState = "applied"
	StateUndone    ChangeState = "undone"
	StateFailed    ChangeState = "failed"
	StateStuck     ChangeState = "stuck" // something in the way; see Note
)

// OpenStates are those of a change that is not over: it may still alter files.
var OpenStates = []ChangeState{StateRunning, StateReverting, StateStuck}

// Open says whether a change in this state is not over.
func (s ChangeState) Open() bool { return slices.Contains(OpenStates, s) }

// MusicLibrary is Change.Library of the music, which has no name in
// kontor.yaml.
const MusicLibrary = ""

// Change is a plan for one album and, once applied, its log entry.
type Change struct {
	ID int64
	// Library is the library whose folders the steps speak of, by its name in
	// kontor.yaml, or MusicLibrary. The inbox is one for all.
	Library string
	Kind    ChangeKind
	Origin  ChangeOrigin
	Title   string
	Folder  string // the library folder it touches; of a shelve, the inbox folder
	// Replaces is the library folder an import puts in the trash as a whole
	// before it copies the new files (E-10), else "". It may be Folder. Of a
	// move it is the folder the book leaves. The undo of such a change has it
	// too.
	Replaces string
	// Joins marks an import that adds the lacking tracks of an album to
	// its folder, which is there (E-10): the names of the audio files the
	// folder held at the preview, else none. The undo of such a change has
	// them too.
	Joins   []string
	State   ChangeState
	Note    string    // why it failed
	Cut     bool      // it is running, but was interrupted: nobody is at it
	Undoes  int64     // the change this one takes back, or 0
	Created time.Time // of its preview
	Ended   time.Time // when it was applied or failed; zero: not yet, or not kept
	Run     int64     // the run of many it was made in, as its library counts them, or 0
	// Proposed marks a change that writes what MusicBrainz proposes for an
	// album that is there: an edit from a comparison, a replacement or
	// completion. Spared are the protected fields (T-03) it was planned around.
	Proposed bool
	Spared   []string
	// Doubts are why a replacement is not proven to be better and whole
	// (Z-12); the owner decides. Of an audiobook they name the files that lack
	// only their last moment.
	Doubts []Doubt
	// Report is what a previewed import was decided by (#291). It is written
	// with the change and read on its own, never with it.
	Report *ImportReport
	Steps  []Step
}

// When is the time the history tells of a change: its end, else that of its
// preview.
func (c Change) When() time.Time {
	if c.Ended.IsZero() {
		return c.Created
	}
	return c.Ended
}

// AlbumCopy is one copy of an album, as a replacement compares it.
type AlbumCopy struct {
	Tracks []Track
	// Cuts say where the highs of its lossless files stop; of the new copy one
	// for each of Tracks, empty if not measured.
	Cuts   []Cutoff
	Quiet  []bool // of the new copy: too little sound to tell, nothing failed
	Frayed []bool // of the old copy: it lacks only its last moment
}

// Doubt is one such reason.
type Doubt struct {
	Kind DoubtKind `json:"kind"`
	Name string    `json:"name,omitempty"` // of the title or file it is about
}

// DoubtKind names a Doubt; the texts are inbox.doubt.<kind>, of DoubtFrayed arrival.frayed.
type DoubtKind string

const (
	DoubtLost       DoubtKind = "lost"       // a title of the old album the new one lacks
	DoubtWorse      DoubtKind = "worse"      // a title comes in lesser quality
	DoubtSame       DoubtKind = "same"       // no title is better
	DoubtDamaged    DoubtKind = "damaged"    // a new file is not whole
	DoubtFrayed     DoubtKind = "frayed"     // a file of an audiobook lacks only its last moment
	DoubtFake       DoubtKind = "fake"       // a new file looks made from a lossy one
	DoubtUnmeasured DoubtKind = "unmeasured" // nobody could measure whether these do
	DoubtUnread     DoubtKind = "unread"     // an old file that cannot be read may be lacking
	DoubtOther      DoubtKind = "other"      // a title may be another recording
)

// Preview is what says whether the planned import of a folder still holds.
type Preview struct {
	ID      int64
	Created time.Time
	Cleared bool // it takes all it copies out of the inbox (plan.Cleared)
}

// Moves says whether a change, or the one it undoes, only moves a book from
// Replaces to Folder.
func (c Change) Moves() bool {
	return c.Replaces != "" && len(c.Steps) > 0 && !slices.ContainsFunc(c.Steps, func(step Step) bool {
		return step.Kind != StepMove || step.From.Root != RootLibrary || step.To.Root != RootLibrary
	})
}

// Retires says whether a change, or the one it undoes, only moves originals
// between backup and the trash. Its Folder is "backup:<entry>": a plain name
// would be taken for a folder of the inbox or the library.
func (c Change) Retires() bool {
	return len(c.Steps) > 0 && !slices.ContainsFunc(c.Steps, func(step Step) bool {
		return step.From.Root != RootBackup && step.To.Root != RootBackup
	})
}

// DoubledMark is in the name of the folder of the trash a removed album goes to.
const DoubledMark = "-doubled"

// Removes says whether a change, or the one it undoes, only moves an album that
// is there twice between the library and the trash.
func (c Change) Removes() bool {
	return len(c.Steps) > 0 && !slices.ContainsFunc(c.Steps, func(step Step) bool {
		in, out := step.From, step.To
		if in.Root == RootTrash {
			in, out = out, in
		}
		folder, _, _ := strings.Cut(out.Rel, "/")
		return step.Kind != StepMove || in.Root != RootLibrary || out.Root != RootTrash || !strings.Contains(folder, DoubledMark)
	})
}

// Removed are the folders of the library a change that Removes takes its files
// from, or brings them back to; none lies in another.
//
//	Ann/Fog/CD1/1.flac, Ann/Fog/CD1/Scans/a.jpg, Ann/Fog/CD2/1.flac
//	─► Ann/Fog/CD1, Ann/Fog/CD2
func (c Change) Removed() []string {
	var folders []string
	for _, step := range c.Steps {
		place := step.From
		if place.Root != RootLibrary {
			place = step.To
		}
		folders = append(folders, path.Dir(place.Rel))
	}
	slices.Sort(folders)

	var out []string
	for _, folder := range slices.Compact(folders) {
		if !slices.ContainsFunc(out, func(up string) bool { return LiesBelow(folder, up) }) {
			out = append(out, folder)
		}
	}
	return out
}

// ByFiles says whether the files alone decide if a change of this kind can be taken back:
// it is of one book or album, and refused unless they lie as it left them.
func (k ChangeKind) ByFiles() bool { return k == ChangeMove || k == ChangeText || k == ChangeRemove }

// Route is the folder a book leaves and the one it goes to, for a change that
// Moves: an undo goes the other way.
func (c Change) Route() (from, to string) {
	if c.Kind == ChangeUndo {
		return c.Folder, c.Replaces
	}
	return c.Replaces, c.Folder
}

// DepthOf is the Depth of a step of this change.
func (c Change) DepthOf(step Step) int {
	if !c.Moves() {
		return 0
	}
	_, to := c.Route()
	return strings.Count(strings.TrimPrefix(step.To.Rel, to+"/"), "/") + 1
}

// Source is the inbox folder a change takes its files from: the one all
// of them lie below, e.g. "auto/Fog" for CD1 and CD2 in it.
func (c Change) Source() string {
	out := ""
	for _, step := range c.Steps {
		if step.From.Root != RootInbox {
			continue
		}
		if out == "" {
			out = path.Dir(step.From.Rel)
		}
		for out != "." && !LiesBelow(step.From.Rel, out) {
			out = path.Dir(out)
		}
	}
	return out
}

// StepKind is one of the ways a file may be altered.
type StepKind string

const (
	StepCopy  StepKind = "copy"  // From to To, with the tags changed on the way
	StepMove  StepKind = "move"  // From to To
	StepWrite StepKind = "write" // a new file at To with Content; From is To
)

// ImageAction says what a copy step does to the pictures embedded in the file.
type ImageAction string

const (
	ImagesKeep ImageAction = ""     // as they are
	ImagesDrop ImageAction = "drop" // all removed from the copy (E-18)
)

// Step alters one file. Before and After hold only the tags that change.
// The sums are hashes of the whole file. A write step has From == To, the
// content fetched before the preview, and its hash (ContentSum) as FromSum.
type Step struct {
	Kind    StepKind
	From    Place
	To      Place
	FromSum string // of From when planned
	ToSum   string // of To once the step is done, else ""
	Before  Tags
	After   Tags
	Content string      // of a write step (text or the bytes of a picture), else ""
	Images  ImageAction // of a copy step, else ImagesKeep
	// Depth is how many folders of a book a file lies in when the book moves:
	// 1 for "Fog/x.m4b", 2 for "Fog/CD1/1.mp3"; else 0. Not stored, see DepthOf.
	Depth int
}

// OwnPrefix starts the names of Kontor's own files: the mark of the library,
// and what is half written.
const OwnPrefix = ".kontor-"

// CoverStem is the name the cover of an album gets in the library (E-18).
const CoverStem = "cover"

// PictureExts are the extensions of a picture file taken as a cover.
var PictureExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// IsCover says whether a file of the library, by its name, is the cover of
// its album: "A/B/cover.jpg".
func IsCover(rel string) bool {
	ext := path.Ext(rel)
	return PictureExts[ext] && strings.TrimSuffix(path.Base(rel), ext) == CoverStem
}

// ContentSum is the hash of a file with this content, as scan.Sum gives it.
func ContentSum(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// NoteRestored is the note of a change that was at work when the copy of the
// database was made that is in use again. It is stuck until the files were asked.
const NoteRestored = "was at work when the copy of kontor.db was made that is in use again"

// StateCut is how a running change that was interrupted is told; it is not stored.
const StateCut ChangeState = "interrupted"

// Told is the state to show.
func (c Change) Told() ChangeState {
	if c.Cut {
		return StateCut
	}
	return c.State
}

// WithinInbox says whether a file only moves in the inbox, as between the lanes.
// Such a move of a book, also taken back, is no try to take it in.
func WithinInbox(from, to Root) bool { return from == RootInbox && to == RootInbox }

// SetsAlbumGain says whether a change gives files the loudness of an album,
// which all its discs share.
func (c Change) SetsAlbumGain() bool {
	return slices.ContainsFunc(c.Steps, func(step Step) bool {
		return step.After[TagAlbumGain] != nil || step.After[TagAlbumGainR128] != nil
	})
}
