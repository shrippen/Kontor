package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/musicbrainz"
	matching "kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
)

// Comparing an album with its entry at MusicBrainz (T-02). The owner picks
// fields; writing them is the way of a tag edit (edit.go).
//
//	AskCompare ─► jobs: ask MusicBrainz, keep the release
//	Comparison ─► catalogue + release ─► match ─► fields old | new
//	AskTake    ─► jobs: preview of the edit ─► AskWrite

// runCompare asks MusicBrainz for the release to compare with.
const runCompare jobs.Kind = "library.compare"

var (
	// ErrNotRelease means the text names no release.
	ErrNotRelease = model.BadInput("neither an address nor an ID of a MusicBrainz release")
	// ErrNoEntry means MusicBrainz has no such release, or none with tracks.
	ErrNoEntry = errors.New("MusicBrainz has no release under this ID")
	// ErrNoCompare means nothing can be asked: MusicBrainz is not wired in.
	ErrNoCompare = model.Unavailable("comparing is not possible now")
)

// source is what comparing needs; without releases it is off.
type source struct {
	releases Releases
	names    settings.ArtistLanguage
	rules    plan.TagRules
}

// UseReleases lets the owner compare albums. names and rules are those of the
// imports. Call it before use, after UseJobs.
func (s *Service) UseReleases(releases Releases, names settings.ArtistLanguage, rules plan.TagRules) {
	s.source = source{releases: releases, names: names, rules: rules}
}

// Names are the rules of the artists' names that imports follow.
func (s *Service) Names() settings.ArtistLanguage { return s.source.names }

// Comparison is an album beside its entry at MusicBrainz.
type Comparison struct {
	Can     bool // false while the files may not be written
	Waiting bool // MusicBrainz is asked
	Failed  error

	ReleaseID string // compared with; "" before the first question
	Asked     time.Time
	Stamp     string // for AskTake
	Unfit     bool   // the tracks do not fit the release
	Lacking   int    // tracks of the release without a file
	Fields    []model.FieldDiff
	Kept      []string // the protected tags of the album (T-03)
}

// AskCompare queues asking MusicBrainz for the release an album is compared
// with: text is its address or ID, "" for the one the album is tagged with.
func (s *Service) AskCompare(folder, text string) error {
	if s.source.releases == nil || s.shown.queue == nil {
		return ErrNoCompare
	}
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return err
	}
	id, ok := musicbrainz.ReleaseID(strings.TrimSpace(text))
	if strings.TrimSpace(text) == "" {
		id, ok = musicbrainz.ReleaseID(entry.Album.ReleaseID)
	}
	if !ok {
		return ErrNotRelease
	}

	if err := s.albums.DropCompared(folder); err != nil {
		return err
	}
	return s.shown.queue.Add(jobs.Job{Kind: runCompare, Key: folder, Run: func(ctx context.Context) error {
		return s.fetchCompared(ctx, folder, id)
	}})
}

func (s *Service) fetchCompared(ctx context.Context, folder, id string) error {
	release, err := s.source.releases.Release(ctx, id)
	if errors.Is(err, musicbrainz.ErrNotFound) {
		return ErrNoEntry
	}
	if err != nil {
		return err
	}
	return s.albums.SetCompared(folder, model.Compared{Release: release, Asked: time.Now()})
}

// compared returns the kept release of an album. One kept without the
// service's answer cannot be named in English: it counts as not asked.
func (s *Service) compared(folder string) (model.Compared, bool, error) {
	compared, ok, err := s.albums.Compared(folder)
	unnamed := s.source.names.Renames() && compared.Release.Source == nil
	return compared, ok && !unnamed, err
}

// Comparison says where the comparison of an album stands.
func (s *Service) Comparison(folder string) (Comparison, error) {
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return Comparison{}, err
	}
	out := Comparison{Can: s.edits.queue != nil && s.edits.queue.Serving()}
	if s.shown.queue != nil {
		out.Waiting = s.shown.queue.Busy(runCompare, folder)
		out.Failed = s.shown.queue.Err(runCompare, folder)
	}
	if out.Kept, err = s.albums.Kept(folder); err != nil {
		return out, err
	}
	compared, ok, err := s.compared(folder)
	if err != nil || !ok || out.Waiting {
		return out, err
	}
	out.ReleaseID, out.Asked = compared.Release.ID, compared.Asked
	out.Stamp = compareStamp(entry, compared)

	fields, lacking, err := s.fieldsAgainst(entry, compared.Release)
	if errors.Is(err, errUnfit) {
		out.Unfit = true
		return out, nil
	}
	for i := range fields {
		fields[i].Kept = isKept(out.Kept, fields[i].Tag)
	}
	out.Fields, out.Lacking = fields, lacking
	return out, err
}

// errUnfit means match cannot say which file is which track.
var errUnfit = errors.New("the tracks do not fit the release")

// compareStamp changes with the album and the answer compared with.
func compareStamp(entry model.Entry, compared model.Compared) string {
	hash := sha256.New()
	_ = json.NewEncoder(hash).Encode([]any{checks.Stamp(entry), compared.Release.ID, compared.Asked.Unix()})
	return hex.EncodeToString(hash.Sum(nil))
}

// fieldsAgainst compares each readable track of an album with its track on
// the release, by the rules of the imports.
func (s *Service) fieldsAgainst(entry model.Entry, release model.Release) ([]model.FieldDiff, int, error) {
	var rows []model.TrackRow
	var files []model.Track
	for _, track := range entry.Tracks {
		if track.Problem != "" {
			continue
		}
		file := track.Track
		file.Place = model.Place{Root: model.RootLibrary, Rel: path.Join(entry.Album.Folder, track.Name)}
		rows, files = append(rows, track), append(files, file)
	}
	if len(files) == 0 {
		return nil, 0, errUnfit
	}
	proposal := checks.Named(release, s.source.names)
	order, err := matching.Assign(files, proposal.Tracks)
	if err != nil {
		return nil, 0, errUnfit
	}

	wanted, lacking := make([]model.Tags, len(rows)), 0
	for t, f := range order {
		if f == matching.NoFile {
			lacking++
			continue
		}
		wanted[f] = s.source.rules.Only(rows[f].Tags, s.source.rules.OfferGenres(proposal.Tracks[t].Tags, rows[f].Name))
	}
	fields := checks.Compare(rows, wanted)
	checks.HoldOriginals(fields, release, s.source.names)
	return fields, lacking, nil
}

// Picked names one row to take: the field and its row in Comparison.
type Picked struct{ Field, Row int }

// ReadPicked reads "3" or "3.1" as a form names a row.
func ReadPicked(text string) (Picked, bool) {
	field, row, two := strings.Cut(text, ".")
	out := Picked{}
	var err error
	if out.Field, err = strconv.Atoi(field); err != nil {
		return out, false
	}
	if two {
		out.Row, err = strconv.Atoi(row)
	}
	return out, err == nil
}

// AskTake queues the preview of an edit that writes the picked rows.
func (s *Service) AskTake(folder, stamp string, picked []Picked) error {
	entry, err := s.editable(folder)
	if err != nil {
		return err
	}
	compared, ok, err := s.compared(folder)
	if err != nil {
		return err
	}
	if !ok || compareStamp(entry, compared) != stamp {
		return ErrStale
	}
	fields, _, err := s.fieldsAgainst(entry, compared.Release)
	if errors.Is(err, errUnfit) {
		return ErrStale
	}
	if err != nil {
		return err
	}

	kept, err := s.albums.Kept(folder)
	if err != nil {
		return err
	}
	for i := range fields {
		fields[i].Kept = isKept(kept, fields[i].Tag)
	}
	tags := taken(entry, fields, picked)
	if len(tags) == 0 {
		return ErrSame
	}
	album := checks.Stamp(entry)
	return s.edits.queue.Add(jobs.Job{Kind: runEdit, Key: folder, Run: func(ctx context.Context) error {
		id, err := s.previewEdit(ctx, entry, album, tags, mark{from: byProposal})
		if err != nil {
			return err
		}
		compared.Change = id
		return s.albums.SetCompared(folder, compared)
	}})
}

// taken is what the picked rows ask of each file.
func taken(entry model.Entry, fields []model.FieldDiff, picked []Picked) map[string]model.Tags {
	out := map[string]model.Tags{}
	for _, one := range picked {
		if one.Field < 0 || one.Field >= len(fields) || !fields[one.Field].Differ || fields[one.Field].Kept {
			continue
		}
		field := fields[one.Field]
		if one.Row < 0 || one.Row >= len(field.Rows) {
			continue
		}
		row := field.Rows[one.Row]
		for _, track := range entry.Tracks {
			if track.Problem != "" || row.File != "" && row.File != track.Name {
				continue
			}
			if out[track.Name] == nil {
				out[track.Name] = model.Tags{}
			}
			write(out[track.Name], track.Tags, fields, field.Tag, row.Now)
		}
	}
	return out
}

// write wishes a value under the name of the release. A file that has the
// tag only under another name, as "YEAR" for "DATE", loses that one.
func write(want, have model.Tags, fields []model.FieldDiff, name string, values []string) {
	want[name] = values
	if _, ok := have[name]; ok {
		return
	}
	for other := range have {
		own := slices.ContainsFunc(fields, func(f model.FieldDiff) bool { return f.Tag == other })
		if !own && plan.SameTag(name, other) {
			want[other] = nil
		}
	}
}

// took settles the changed entry of an album once a preview of its
// comparison is written (Z-03): the owner has seen all of it, so what he left
// is hidden until the entry says something new.
func (s *Service) took(folder string, id int64) error {
	compared, ok, err := s.compared(folder)
	if err != nil || !ok || compared.Change != id {
		return err
	}
	entry, err := s.albums.Entry(folder)
	if err != nil || entry.Album.ReleaseID != compared.Release.ID {
		return err // compared with another release: the next check tells
	}

	left := checks.RevisedNamed(entry.Tracks, compared.Release, s.source.names)
	if err := s.albums.SetRevised(folder, compared.Release.ID, left, compared.Asked, compared.Asked.Add(revisedFor)); err != nil {
		return err
	}
	return s.albums.HideRevised(folder)
}
