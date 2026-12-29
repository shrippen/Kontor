package inbox

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// The owner assigns the files of a folder to the tracks of a release by hand
// (E-08):
//
//	AskPairing ─► job reads files and release ─► page ─► Pair ─► preview
//
// His choice goes into every preview of his of that folder as that release,
// never into one of auto, and holds until the folder is written to or he
// saves another one: reading for another release keeps it.

const (
	askPair jobs.Kind = "inbox.pair" // read what the page of a pairing shows
	// askVoid voids the previews made before the choice changed, after the
	// jobs that were at work then.
	askVoid jobs.Kind = "inbox.void"
)

var (
	// ErrUnchosen means a file has neither a track nor "not part".
	ErrUnchosen = model.BadInput("say for each file which track it is, or that it does not belong")
	// ErrNoPairing means there is nothing read to choose for.
	ErrNoPairing = model.Unavailable("read the files of the folder again first")
)

// PairState is how far a pairing is.
type PairState string

const (
	PairNone    PairState = "none"    // nothing read
	PairReading PairState = "reading" // the job waits or runs
	PairReady   PairState = "ready"
	PairExpired PairState = "expired" // the folder changed since
	PairFailed  PairState = "failed"
)

// PairView is what the page of a pairing shows.
type PairView struct {
	model.Pairing
	State PairState
}

// AskPairing queues the reading of a folder and a release for the owner to
// assign. What is read already stays, with his choice, and the release of a
// saved choice is not read again.
func (s *Service) AskPairing(folder, release string) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	f, err := s.known(folder)
	if err != nil {
		return err
	}
	if prepare.IsBootleg(folder) {
		return ErrBootleg
	}
	id, ok := musicbrainz.ReleaseID(strings.TrimSpace(release))
	if !ok {
		return ErrNoRelease
	}

	stored, err := s.matches.Pairings()
	if err != nil {
		return err
	}
	p, there := stored[folder]
	if there && p.Release == id && p.Bad == "" && p.Of(f) {
		return nil
	}
	if saved := p.Assigned(); saved != nil && saved.Release == id && saved.Of(f) {
		return s.matches.SetPairing(*saved)
	}
	return s.enqueue(ask{kind: askPair, folder: folder, wish: wish{previewWish: previewWish{Release: id}}})
}

// pairLocked reads a pairing and keeps it, or why that was not possible.
func (s *Service) pairLocked(ctx context.Context, f model.Found, release string) error {
	p, err := s.prep.Pairing(ctx, f.Folder, release)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.Warn("read a folder to assign it", "folder", f.Folder, "release", release, "err", err)
		p = model.Pairing{Folder: f.Folder, Release: release, Bad: faultOf(err)}
	}
	p.Changed, p.Files, p.Bytes = f.Changed, f.Files, f.Bytes

	stored, err := s.matches.Pairings()
	if err != nil {
		return err
	}
	old := stored[f.Folder]
	p.Void = old.Void
	if saved := old.Assigned(); saved != nil && saved.Of(f) {
		p.Saved = saved
	}
	return s.matches.SetPairing(p)
}

// faultOf sorts why a pairing could not be read.
func faultOf(err error) model.PairFault {
	switch {
	case prepare.FolderFault(err):
		return model.FaultFolder
	case prepare.Transient(err):
		return model.FaultLater
	}
	return model.FaultRelease
}

// Pairing is what is read of a folder for the owner to assign. It reads no
// file.
func (s *Service) Pairing(folder string) (PairView, error) {
	out := PairView{Pairing: model.Pairing{Folder: folder}, State: PairNone}
	// The queue first: a reading that ends in between has stored by then what
	// is read below.
	reading := s.queue.Busy(askPair, folder)

	f, err := s.known(folder)
	if err != nil {
		return out, err
	}
	stored, err := s.matches.Pairings()
	if err != nil {
		return out, err
	}

	p, there := stored[folder]
	if there {
		out.Pairing = p
	}
	switch {
	case reading:
		out.State = PairReading
	case !there:
	case !p.Of(f):
		out.State = PairExpired
	case p.Bad != "":
		out.State = PairFailed
	default:
		out.State = PairReady
	}
	return out, nil
}

// Pair keeps the owner's choice, for each file a track or model.NotPart, and
// queues the preview with it.
func (s *Service) Pair(folder, release string, chosen []int) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	view, err := s.Pairing(folder)
	if err != nil {
		return err
	}
	if view.State != PairReady || view.Release != release || len(chosen) != len(view.Inbox) {
		return ErrNoPairing
	}
	if err := choiceHolds(chosen, len(view.Tracks)); err != nil {
		return err
	}

	view.Chosen, view.Saved = chosen, nil
	if err := s.matches.SetPairing(view.Pairing); err != nil {
		return err
	}
	if err := s.reassigned(folder); err != nil {
		return err
	}
	return s.AskPreview(folder, release, prepare.PreviewAdd, "")
}

// choiceHolds refuses a choice with a file left open, a track twice or no
// track at all.
func choiceHolds(chosen []int, tracks int) error {
	taken := map[int]bool{}
	for _, t := range chosen {
		if t == model.NotPart {
			continue
		}
		if t < 0 || t >= tracks {
			return ErrUnchosen
		}
		if taken[t] {
			return prepare.ErrTwice
		}
		taken[t] = true
	}
	if len(taken) == 0 {
		return prepare.ErrNoTrack
	}
	return nil
}

// Unpair forgets the owner's choice.
func (s *Service) Unpair(folder string) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	stored, err := s.matches.Pairings()
	p, there := stored[folder]
	if err != nil || !there {
		return err
	}
	p.Chosen, p.Saved = nil, nil
	if err := s.matches.SetPairing(p); err != nil {
		return err
	}
	return s.reassigned(folder)
}

// reassigned voids the previews of a folder whose choice changed: what is
// there now, and what a job at work may still plan.
func (s *Service) reassigned(folder string) error {
	if err := s.voidPreviews(folder); err != nil {
		return err
	}
	return s.enqueue(ask{kind: askVoid, folder: folder})
}

// voidPreviews marks the previews the folder has as not to be stored.
func (s *Service) voidPreviews(folder string) error {
	planned, err := s.changes.Planned(folder)
	if err != nil || planned.ID == 0 {
		return err
	}
	stored, err := s.matches.Pairings()
	if err != nil {
		return err
	}
	p := stored[folder]
	p.Folder, p.Void = folder, planned.ID
	return s.matches.SetPairing(p)
}

// voided says whether the preview was made before the choice changed.
func (s *Service) voided(folder string, id int64) (bool, error) {
	stored, err := s.matches.Pairings()
	return id <= stored[folder].Void, err
}

// choices are the folders the owner assigned by hand, by folder.
func (s *Service) choices() (map[string]model.Pairing, error) {
	all, err := s.matches.Pairings()
	out := map[string]model.Pairing{}
	for folder, p := range all {
		if saved := p.Assigned(); saved != nil {
			out[folder] = *saved
		}
	}
	return out, err
}

// held marks a row the owner assigned by hand: it waits for him. One written
// to since says so. pairs are all stored pairings.
func held(r *Result, pairs map[string]model.Pairing) {
	r.void = pairs[r.Folder].Void
	p := pairs[r.Folder].Assigned()
	if p == nil {
		return
	}
	r.Paired, r.Unpaired = p.Of(r.Found), !p.Of(r.Found)
	if !r.Paired {
		return
	}
	r.Auto, r.Blocked = false, ""
	r.assigned = assignedTo(*r, *p)
}

// assignedTo is the release of a choice as the search found it, else as it
// was read.
func assignedTo(r Result, p model.Pairing) model.Candidate {
	at := slices.IndexFunc(r.Candidates, func(c model.Candidate) bool { return c.ReleaseID == p.Release })
	if at >= 0 {
		return r.Candidates[at]
	}
	return model.Candidate{ReleaseID: p.Release, Title: p.Title, Artist: p.Artist, Tracks: len(p.Tracks)}
}

// pairedFor is the owner's choice for the folder as this release, or nil.
func (s *Service) pairedFor(folder, release string) (*model.Pairing, error) {
	id, ok := musicbrainz.ReleaseID(release)
	if !ok {
		return nil, nil
	}
	choices, err := s.choices()
	p, there := choices[folder]
	if err != nil || !there || p.Release != id {
		return nil, err
	}
	f, err := s.known(folder)
	if err != nil || !p.Of(f) {
		return nil, err
	}
	return &p, nil
}

// planImport is a preview with the owner's choice of files and tracks, where
// he asks and made one; auto takes what match says.
func (s *Service) planImport(ctx context.Context, folder, release string, origin model.ChangeOrigin, mode prepare.PreviewMode, old string) (prepare.Preview, error) {
	var pair *model.Pairing
	if origin == model.OriginOwner {
		var err error
		if pair, err = s.pairedFor(folder, release); err != nil {
			return prepare.Preview{}, err
		}
	}
	// The report of the import names the releases of the last search.
	searched, err := s.matches.Candidates(folder)
	if err != nil {
		return prepare.Preview{}, err
	}
	return s.prep.PreviewPaired(ctx, folder, release, origin, mode, old, pair, searched)
}

// leftOut says whether the owner's choice left files of the folder out of the
// change that was made of it.
func (s *Service) leftOut(folder string, done model.Change) (bool, error) {
	choices, err := s.choices()
	p, there := choices[folder]
	if err != nil || !there {
		return false, err
	}
	for i, file := range p.Inbox {
		taken := slices.ContainsFunc(done.Steps, func(step model.Step) bool {
			return step.From.Root == model.RootInbox && step.From.Rel == folder+"/"+file.Name
		})
		if p.Chosen[i] == model.NotPart && !taken {
			return true, nil
		}
	}
	return false, nil
}
