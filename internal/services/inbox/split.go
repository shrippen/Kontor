package inbox

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// ErrNoSplit means the search knows fewer than two albums in the folder.
var ErrNoSplit = model.Unavailable("fewer than two albums to split the folder into")

// ErrMoved means the folder is no longer what the owner was shown.
var ErrMoved = model.Unavailable("the folder changed since it was searched")

// Splitting is what a split would do with a folder of several albums, as
// the owner is told before it is asked for.
type Splitting struct {
	Folder string
	Parts  []SplitPart
	Stays  []string // the files that stay, below Folder
	Seen   string   // stands for all this; AskSplit wants it back
}

// SplitPart is one album of the folder and the folder it gets.
type SplitPart struct {
	Name   string
	Tracks int
	To     string // "inbox/<lane>/<name>"
}

// ShowSplit tells what AskSplit would do, from the database alone: no file
// is read, nothing is queued. It refuses as AskSplit does.
func (s *Service) ShowSplit(folder string) (Splitting, error) {
	out := Splitting{Folder: folder}
	f, err := s.splittable(folder)
	if err != nil {
		return out, err
	}
	targets := s.targets(folder, f.Albums)
	out.Stays = model.SplitNames(f.Albums[0].Stays)
	for i, group := range f.Albums {
		out.Parts = append(out.Parts, SplitPart{Name: group.Name, Tracks: group.Tracks, To: "inbox/" + targets[i].Rel})
	}
	out.Seen = s.seen(f)
	return out, nil
}

// seen is one word for what a split of the folder does: which file goes
// where. It differs as soon as one of them does.
func (s *Service) seen(f model.Found) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%#v %#v", f.Albums, s.targets(f.Folder, f.Albums))))
}

// AskSplit queues the split of a folder of several albums (E-12): each
// album's files move to a folder of its own in the same lane. seen is Splitting.Seen
// of what the owner said yes to; ErrMoved if it would be another split now.
func (s *Service) AskSplit(folder, seen string) error {
	f, err := s.splittable(folder)
	if err != nil {
		return err
	}
	if s.seen(f) != seen {
		return ErrMoved
	}
	return s.enqueue(ask{kind: askSplit, folder: folder, wish: wish{Seen: seen}})
}

// splittable returns the stored search of a folder that can be split now.
// It reads only the database.
func (s *Service) splittable(folder string) (model.Found, error) {
	if !s.Writes() {
		return model.Found{}, ErrReadOnly
	}
	found, err := s.matches.All()
	if err != nil {
		return model.Found{}, err
	}
	f, ok := found[folder]
	if !ok {
		return f, ErrNoFolder
	}
	if !divisible(f) {
		return f, ErrNoSplit
	}
	_, state, err := s.changes.Tried(folder)
	if err != nil {
		return f, err
	}
	if s.computing(folder) || standing(state) {
		return f, ErrNoShelve
	}
	for _, to := range s.targets(folder, f.Albums) {
		if _, ok := found[to.Rel]; ok {
			return f, fmt.Errorf("%w: %s", change.ErrOccupied, to)
		}
	}
	return f, nil
}

// divisible says whether a search knows two albums or more and their files.
func divisible(f model.Found) bool { return mixed(f) && f.Albums[0].Files != "" }

// standing says whether an import in this state holds the folder: it runs,
// is stuck, or its album is in the library.
func standing(state model.ChangeState) bool {
	return state.Open() || state == model.StateApplied
}

// targets is the folder of each group, in the same lane, by the group's
// place in groups. Two groups of one name, case aside, are told apart by a
// number.
//
//	preview/Mix + "Fog" -> preview/Mix - Fog
func (s *Service) targets(folder string, groups []model.Group) []model.Place {
	lane, _, _ := strings.Cut(folder, "/")
	out := make([]model.Place, len(groups))
	taken := map[string]bool{}
	for i, group := range groups {
		name := s.rules.Paths.Name(path.Base(folder), group.Name, "")
		for n := 2; taken[strings.ToLower(name)]; n++ {
			name = s.rules.Paths.Name(path.Base(folder), group.Name, fmt.Sprintf(" (%d)", n))
		}
		taken[strings.ToLower(name)] = true
		out[i] = model.Place{Root: model.RootInbox, Rel: path.Join(lane, name)}
	}
	return out
}

// splitLocked splits a folder as the owner saw it, unless an import of it
// holds it. What fails is stored as its problem. The old folder and the new ones are searched
// anew.
func (s *Service) splitLocked(ctx context.Context, f model.Found, seen string) error {
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil {
		return err
	}
	if standing(state) || !divisible(f) {
		slog.Warn("ask dropped: the folder cannot be split", "folder", f.Folder)
		return nil
	}
	if s.seen(f) != seen {
		slog.Warn("ask dropped: the folder is not what was shown", "folder", f.Folder)
		return nil
	}
	if err := s.changes.InboxWritable(); err != nil {
		return err
	}

	stale, err := s.split(ctx, f)
	if err != nil {
		return s.outcome(ctx, f, workSplit, err, retryNever)
	}
	slog.Info("album split done", "folder", f.Folder)
	return s.matches.Drop(stale)
}

// asStored is the groups as the database gives them back: JSON puts U+FFFD
// for each byte of a file name that is not UTF-8.
func asStored(groups []model.Group) []model.Group {
	out := slices.Clone(groups)
	for i := range out {
		for _, text := range []*string{&out[i].Name, &out[i].Files, &out[i].Stays} {
			*text = string([]rune(*text))
		}
	}
	return out
}

// split carries out the split a search knows, if the files are still those,
// and returns the folders whose
// stored searches no longer hold.
func (s *Service) split(ctx context.Context, f model.Found) (stale []string, err error) {
	now, err := s.prep.AlbumsOf(f.Folder)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(asStored(now), asStored(f.Albums)) {
		return nil, ErrMoved
	}

	targets := s.targets(f.Folder, now)
	stale = []string{f.Folder}
	var parts []plan.Part
	for i, group := range now {
		held, err := change.Sums(ctx, s.folders, model.Place{Root: model.RootInbox, Rel: f.Folder}, model.SplitNames(group.Files))
		if err != nil {
			return nil, err
		}
		parts = append(parts, plan.Part{To: targets[i], Held: held})
		stale = append(stale, targets[i].Rel)
	}

	planned, err := plan.Split(f.Folder, parts)
	if err != nil {
		return nil, err
	}
	if planned, err = s.changes.Preview(planned, model.OriginOwner); err != nil {
		return nil, err
	}
	return stale, s.changes.Apply(planned.ID)
}
