package library

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Editing tags (T-01): the form shows what the catalogue holds, and nothing
// is written before the owner has seen the preview.
//
//	Form ─► AskEdit ─► jobs: read the files, plan, preview ─► AskWrite ─► jobs: apply

const (
	// runEdit is the preview and the writing: one forgets why the other failed.
	runEdit jobs.Kind = "library.edit"
)

var (
	// ErrReadOnly means nothing is written now: the read-only switch is on.
	ErrReadOnly = model.ErrReadOnly
	// ErrSame means the form changes nothing.
	ErrSame = plan.ErrSame
	// ErrStale means the album is no longer what the form showed.
	ErrStale = model.Unavailable("the album was changed since; open the form again")
	// ErrNoEdit means there is no such preview, or it is no longer the newest.
	ErrNoEdit = model.Unavailable("there is no such preview")
	// ErrTagName means a tag cannot have this name.
	ErrTagName = model.BadInput("not a name for a tag")
	// ErrSharedValue keeps one disc from being written without the others.
	ErrSharedValue = model.Unavailable("the discs of this album are written together: use the loudness page, and compute it anew if it is not there")
	// ErrUnread means the tags are written, but the catalogue has not read the
	// album since.
	ErrUnread = errors.New("written, but not read since")
)

// Between separates the values of a tag in a form, as the pages show them.
const Between = "; "

// maxTagName is the longest name a new tag may get.
const maxTagName = 64

// maxFields is the most fields of single tracks a form has; Go reads at
// most 10,000 of a form. An album above it shows only trackTags.
const maxFields = 8000

// albumTags are the fields of an album a form always has, in this order;
// trackTags those of a track.
var (
	albumTags = []string{model.TagAlbum, model.TagAlbumArtist, model.TagDate, model.TagOriginalDate, model.TagGenre, model.TagLabel, model.TagReleaseType}
	trackTags = []string{model.TagDisc, model.TagTrack, model.TagTitle, model.TagArtist}
	// oneValue are the tags whose text is one value, semicolons and all.
	oneValue = []string{model.TagAlbum, model.TagTitle, model.TagDate, model.TagOriginalDate, model.TagDisc, model.TagTrack}
)

// edits is what editing needs; without a queue it is off.
type edits struct {
	changes *change.Service
	queue   *jobs.Queue
}

// guards refuse a preview that may not be carried out. services/albumcare
// registers them. They are needed without a run too: an edit by hand can give
// one disc the value of its album.
type guards struct {
	apply func(planned model.Change) error // whoever carries it out
	page  func(planned model.Change) error // the page of an edit, too
}

// GuardDiscs has apply asked before any preview is carried out, and page before
// that of an edit is queued. Without them no edit gets the value of an album.
func (s *Service) GuardDiscs(apply, page func(planned model.Change) error) {
	s.guards = guards{apply: apply, page: page}
}

// guardSays asks a guard. Without one nothing knows whether an album is one of
// several discs: a value of the album is refused.
func guardSays(guard func(model.Change) error, planned model.Change) error {
	if guard != nil {
		return guard(planned)
	}
	if planned.Kind == model.ChangeEdit && planned.SetsAlbumGain() {
		return ErrSharedValue
	}
	return nil
}

// UseChanges lets the owner edit tags. Call it before the pages are served.
func (s *Service) UseChanges(changes *change.Service, queue *jobs.Queue) {
	s.edits = edits{changes: changes, queue: queue}
	// Asked when a change is carried out, so GuardDiscs may come later.
	changes.Guard(func(planned model.Change) error { return guardSays(s.guards.apply, planned) })
	s.resumes()
}

// wisher says whose values an edit writes.
type wisher int

const (
	byHand     wisher = iota // the owner's own: any field
	byProposal               // MusicBrainz': not the protected ones (T-03)
)

// mark is what an edit is stored with: whose values, and of which run.
type mark struct {
	from wisher
	run  int64 // 0: an edit of its own
}

// Field is one tag of a form.
type Field struct {
	Name  string
	Value string // several joined by "; "; "" when Mixed
	Mixed bool   // the tracks differ
	Also  string // another name the files have it under while Value is "", as "YEAR" for "DATE"
}

// TrackForm is one track of a form.
type TrackForm struct {
	File   string
	Fields []Field // trackTags
	More   []Field // what else differs from track to track
}

// Form is what may be changed on an album.
type Form struct {
	Stamp  string  // tells whether the album is still the same
	Fields []Field // albumTags
	More   []Field // what else all tracks share
	Tracks []TrackForm
	Cut    bool // too many tracks to show all their tags
}

// Edit is where the edit of an album stands.
type Edit struct {
	Can       bool // false while read-only
	Waiting   bool // a preview or the writing waits or runs
	Failed    error
	Planned   int64 // the change the preview shows, or 0
	Summary   change.Summary
	Originals int // the files it puts in the trash
}

// Wanted is what a form asks for: the text of each field sent, by the names
// the form gave them.
type Wanted struct {
	Stamp  string
	Album  map[string]string
	Clear  []string // Mixed fields of the album to empty
	New    Field    // a tag to set on every track; Name "" for none
	Tracks map[int]map[string]string
}

// Form returns the fields of an album.
func (s *Service) Form(folder string) (Form, error) {
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return Form{}, err
	}
	return formOf(entry), nil
}

// formOf leaves out tracks that cannot be read, and lyrics: they are a file
// of their own (Y-03).
func formOf(entry model.Entry) Form {
	form := Form{Stamp: checks.Stamp(entry)}
	rows := make([]map[string]string, len(entry.Tracks))
	names := map[string]bool{}
	for i, track := range entry.Tracks {
		rows[i] = shown(track.Tags)
		for name := range rows[i] {
			names[name] = true
		}
	}

	others := otherTags(names)
	for _, name := range albumTags {
		form.Fields = append(form.Fields, hinted(fieldOf(entry, rows, name), others))
	}
	var differ []string
	for _, name := range others {
		field := fieldOf(entry, rows, name)
		if field.Mixed {
			differ = append(differ, name)
			continue
		}
		form.More = append(form.More, field)
	}

	if form.Cut = len(entry.Tracks)*(len(trackTags)+len(differ)) > maxFields; form.Cut {
		differ = nil
	}
	for i, track := range entry.Tracks {
		row := TrackForm{File: track.Name}
		if track.Problem == "" {
			row.Fields, row.More = fieldsOf(rows[i], trackTags), fieldsOf(rows[i], differ)
		}
		form.Tracks = append(form.Tracks, row)
	}
	return form
}

// SharedFields are the fields of an album over these albums, Mixed where their
// tracks differ.
func (s *Service) SharedFields(folders []string) ([]Field, error) {
	fields := make([]Field, len(albumTags))
	first := true
	others := map[string]bool{} // the names of all tags
	err := s.albums.Tagged(folders, func(_ string, track model.TrackRow) {
		if track.Problem != "" {
			return
		}
		row := shown(track.Tags)
		for name := range row {
			others[name] = true
		}
		for i, name := range albumTags {
			switch {
			case first:
				fields[i] = Field{Name: name, Value: row[name]}
			case !fields[i].Mixed && row[name] != fields[i].Value:
				fields[i] = Field{Name: name, Mixed: true}
			}
		}
		first = false
	})
	names := otherTags(others)
	for i := range fields {
		fields[i] = hinted(fields[i], names)
	}
	return fields, err
}

// otherTags are the names among these that no field of its own has.
func otherTags(names map[string]bool) []string {
	for _, name := range slices.Concat(albumTags, trackTags, []string{model.TagLyrics}) {
		delete(names, name)
	}
	return slices.Sorted(maps.Keys(names))
}

// hinted names, on an empty field, the other tag that means the same: "YEAR"
// on an empty date.
func hinted(field Field, others []string) Field {
	i := slices.IndexFunc(others, func(other string) bool { return plan.SameTag(field.Name, other) })
	if field.Value == "" && !field.Mixed && i >= 0 {
		field.Also = others[i]
	}
	return field
}

func fieldsOf(row map[string]string, names []string) []Field {
	out := make([]Field, 0, len(names))
	for _, name := range names {
		out = append(out, Field{Name: name, Value: row[name]})
	}
	return out
}

// fieldOf is a tag over all tracks that can be read.
func fieldOf(entry model.Entry, rows []map[string]string, name string) Field {
	field, first := Field{Name: name}, true
	for i, row := range rows {
		switch {
		case entry.Tracks[i].Problem != "":
		case first:
			field.Value, first = row[name], false
		case row[name] != field.Value:
			return Field{Name: name, Mixed: true}
		}
	}
	return field
}

// shown is the tags of a track as a form has them, each under its name in
// the file. A browser takes line breaks out of a field: they must not look
// like an edit.
func shown(tags model.Tags) map[string]string {
	out := make(map[string]string, len(tags))
	for name, values := range tags {
		out[name] = strings.NewReplacer("\r", "", "\n", "").Replace(strings.Join(values, Between))
	}
	return out
}

// tagsFor is what a form asks of each track, by its file: only the fields
// whose text is another than the one shown.
func (want Wanted) tagsFor(entry model.Entry) (map[string]model.Tags, error) {
	form := formOf(entry)
	common, err := want.Common(form)
	if err != nil {
		return nil, err
	}

	out := map[string]model.Tags{}
	for i, track := range entry.Tracks {
		if track.Problem != "" {
			continue
		}
		tags := maps.Clone(common)
		for _, field := range slices.Concat(form.Tracks[i].Fields, form.Tracks[i].More) {
			if text, sent := want.Tracks[i][field.Name]; sent && text != field.Value {
				tags[field.Name] = valuesOf(field.Name, text)
			}
		}
		if len(tags) > 0 {
			out[track.Name] = tags
		}
	}
	if len(out) == 0 {
		return nil, ErrSame
	}
	return out, nil
}

// Common is what a form asks of every track.
func (want Wanted) Common(form Form) (model.Tags, error) {
	out := model.Tags{}
	for _, field := range slices.Concat(form.Fields, form.More) {
		text, sent := want.Album[field.Name]
		if sent && text != field.Value {
			out[field.Name] = valuesOf(field.Name, text)
		}
		if field.Mixed && text == "" && slices.Contains(want.Clear, field.Name) {
			out[field.Name] = nil
		}
	}
	if want.New.Name == "" {
		return out, nil
	}

	name := strings.ToUpper(strings.TrimSpace(want.New.Name))
	if err := checkName(name); err != nil {
		return nil, err
	}
	out[name] = valuesOf(name, want.New.Value)
	return out, nil
}

// checkName refuses what some format could not hold as the name of a tag.
func checkName(name string) error {
	ok := name != "" && len(name) <= maxTagName && !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r > '}' || r == '=' })
	if !ok || name == model.TagLyrics {
		return fmt.Errorf("%w: %q", ErrTagName, name)
	}
	return nil
}

// valuesOf turns the text of a field into values; none when it is empty.
func valuesOf(name, text string) []string {
	if text = strings.TrimSpace(text); text != "" && slices.Contains(oneValue, name) {
		return []string{text}
	}
	var out []string
	for value := range strings.SplitSeq(text, strings.TrimSpace(Between)) {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// Editing says where the edit of an album stands.
func (s *Service) Editing(folder string) (Edit, error) {
	if s.edits.queue == nil {
		return Edit{}, nil
	}
	queue := s.edits.queue
	out := Edit{Can: queue.Serving(), Waiting: queue.Busy(runEdit, folder)}
	if out.Waiting {
		return out, nil
	}
	out.Failed = queue.Err(runEdit, folder)

	planned, err := s.edits.changes.PlannedEdit(folder)
	if err != nil {
		return out, err
	}
	out.Planned = planned.ID
	steps, originals := change.Originals(change.View(planned))
	out.Summary, out.Originals = change.Summed(steps), originals
	return out, nil
}

// AskEdit queues the preview of what a form asks for.
func (s *Service) AskEdit(folder string, want Wanted) error {
	entry, err := s.editable(folder)
	if err != nil {
		return err
	}
	if checks.Stamp(entry) != want.Stamp {
		return ErrStale
	}
	tags, err := want.tagsFor(entry)
	if err != nil {
		return err
	}
	return s.edits.queue.Add(jobs.Job{Kind: runEdit, Key: folder, Run: func(ctx context.Context) error {
		_, err := s.previewEdit(ctx, entry, want.Stamp, tags, mark{from: byHand})
		return err
	}})
}

// AskWrite queues writing the preview the page showed.
func (s *Service) AskWrite(folder string, id int64) error {
	if _, err := s.editable(folder); err != nil {
		return err
	}
	planned, err := s.edits.changes.PlannedEdit(folder)
	if err != nil {
		return err
	}
	if id == 0 || planned.ID != id {
		return ErrNoEdit
	}
	if err := guardSays(s.guards.page, planned); err != nil {
		return err
	}
	if err := s.edits.changes.Spares(planned); err != nil {
		return err
	}
	return jobs.AddData(s.edits.queue, runEdit, folder, writing{Change: id}, s.editWork)
}

// editRun writes a preview of an edit.
func (s *Service) editRun(folder string, id int64) func(context.Context) error {
	return func(context.Context) error {
		return s.writeOnce(id, func() error { return s.took(folder, id) })
	}
}

// writeOnce writes the preview that was shown, then does what hangs on it. A
// second click, a job repeated after a restart, or one whose change the repair
// applied: nothing to write, but then may be left to do.
func (s *Service) writeOnce(id int64, then func() error) error {
	done, err := s.edits.changes.Get(id)
	if err != nil {
		return err
	}
	if done.State == model.StateApplied {
		return then()
	}
	if err := s.Written(id, s.edits.changes.Apply(id)); err != nil {
		return err
	}
	return then()
}

// WriteShown writes tags, by file, as a change of a run, if catalogue and files
// are still as the stamp tells.
func (s *Service) WriteShown(folder, stamp string, tags map[string]model.Tags, run int64) error {
	entry, err := s.albums.Entry(folder)
	if errors.Is(err, ErrNoAlbum) {
		return ErrStale
	}
	if err != nil {
		return err
	}
	id, err := s.previewEdit(context.Background(), entry, stamp, tags, mark{from: byHand, run: run})
	if err != nil {
		return err
	}
	return s.Written(id, s.edits.changes.Apply(id))
}

// Written tells an error after which the change is done from one that stopped it.
func (s *Service) Written(id int64, failed error) error {
	if failed == nil {
		return nil
	}
	done, err := s.edits.changes.Get(id)
	if err != nil || done.State != model.StateApplied {
		return errors.Join(failed, err)
	}
	return fmt.Errorf("%w: %w", ErrUnread, failed)
}

// editable returns the album, if changing is on.
func (s *Service) editable(folder string) (model.Entry, error) {
	if s.edits.queue == nil || !s.edits.queue.Serving() {
		return model.Entry{}, ErrReadOnly
	}
	return s.albums.Entry(folder)
}

// previewEdit plans on the files themselves: they must be what the
// catalogue, and so the form, holds.
func (s *Service) previewEdit(ctx context.Context, entry model.Entry, stamp string, tags map[string]model.Tags, by mark) (int64, error) {
	folder := entry.Album.Folder
	found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return 0, err
	}
	now := checks.Entry(found)
	if checks.Stamp(now) != stamp {
		return 0, ErrStale
	}

	var wishes []plan.Wish
	for _, track := range now.Tracks {
		want, wanted := tags[track.Name]
		if !wanted {
			continue
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		sum, err := scan.SumAt(s.folders, track.Place)
		if err != nil {
			return 0, err
		}
		wishes = append(wishes, plan.Wish{Track: track.Track, Sum: sum, Tags: want})
	}
	planned, err := plan.Edit(entry.Album.HistoryName(), folder, wishes, time.Now())
	if err != nil {
		return 0, err
	}
	planned.Proposed, planned.Run = by.from == byProposal, by.run
	preview, err := s.edits.changes.Preview(planned, model.OriginOwner)
	return preview.ID, err
}
