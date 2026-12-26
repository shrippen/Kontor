// Package waiting helps the owner to enter an album at MusicBrainz that is
// not there yet (H-01 to H-09). Kontor never sends anything itself: it opens
// the form filled in, and MusicBrainz leads back with the new ID.
//
//	files ─► draft ─► the owner changes it ─► MusicBrainz' form ─► new ID ─► import
//	           ▲ └──► is it there already? (H-06)
//	           └ Discogs, VGMdb: the owner chooses for each field (H-05)
package waiting

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/drivers/discogs"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

const (
	runRead  jobs.Kind = "waiting.read"
	runCheck jobs.Kind = "waiting.check"

	// harmony reads the albums of many shops and fills in the form itself
	// (H-02), https://github.com/kellnerd/harmony.
	harmony = "https://harmony.pulsewidth.org.uk/release"
)

var (
	// ErrNoFolder means no such folder lies in the inbox.
	ErrNoFolder = model.NotFound("no such folder in the inbox")
	// ErrReadOnly means nothing runs in the background now.
	ErrReadOnly = model.ErrReadOnly
	// ErrNoDraft means the files were not read yet.
	ErrNoDraft = model.Unavailable("the files of this album were not read yet")
	// ErrNoDiscogs means there is no token to ask Discogs with.
	ErrNoDiscogs = model.Unavailable("asking Discogs needs a token")
	// ErrDraft means a value of a draft is not one MusicBrainz takes.
	ErrDraft = model.BadInput("not possible in an entry")
)

// Catalogue is what tells whether an album is entered already.
type Catalogue interface {
	Search(ctx context.Context, q model.Query) ([]model.Candidate, error)
	ByAddress(ctx context.Context, address string) ([]model.Candidate, error)
	ByBarcode(ctx context.Context, barcode string) ([]model.Candidate, error)
}

// Service keeps the drafts.
type Service struct {
	folders files.Folders
	drafts  *repos.Drafts
	matches *repos.Matches
	source  Catalogue
	queue   *jobs.Queue
	discogs Releases // nil without a token
}

// New returns the service.
func New(folders files.Folders, drafts *repos.Drafts, matches *repos.Matches, source Catalogue, queue *jobs.Queue) *Service {
	return &Service{folders: folders, drafts: drafts, matches: matches, source: source, queue: queue}
}

// Page is all the page of an entry shows.
type Page struct {
	model.StoredDraft
	Folder   string
	There    bool   // a draft was made
	Working  bool   // the files are read
	Checking bool   // MusicBrainz is asked
	Asking   bool   // Discogs is asked
	Failed   error  // why the last of them failed, or nil
	Source   string // where the album comes from, or ""
	Harmony  string // the address to look it up there, or ""
	Ready    bool   // MusicBrainz would take it: title, artist, tracks, and not stale
	Stale    bool   // the folder holds other files than when they were read
	Discogs  bool   // it can be asked
	Sources  []model.DraftSource
	Choices  []Choice
}

// Page reads the draft of an inbox folder.
func (s *Service) Page(folder string) (Page, error) {
	found, source, err := s.known(folder)
	if err != nil {
		return Page{}, err
	}
	out := Page{Folder: folder, Source: source, Working: s.queue.Busy(runRead, folder), Checking: s.queue.Busy(runCheck, folder),
		Asking: s.queue.Busy(runDiscogs, folder), Discogs: s.discogs != nil,
		Failed: errors.Join(s.queue.Err(runRead, folder), s.queue.Err(runCheck, folder), s.queue.Err(runDiscogs, folder))}
	if out.StoredDraft, out.There, err = s.drafts.Get(path.Base(folder)); err != nil {
		return Page{}, err
	}
	if out.Sources, err = s.drafts.Sources(path.Base(folder)); err != nil {
		return Page{}, err
	}
	out.Choices = choices(out.Draft, out.Sources)
	out.Harmony = lookup(source, out.Barcode)
	out.Stale = out.There && (out.Files != found.Files || out.Bytes != found.Bytes)
	out.Ready = !out.Stale && out.Title != "" && out.Artist != "" && len(out.Discs) > 0
	return out, nil
}

// known is what a folder of the inbox holds and where it comes from, or
// ErrNoFolder.
func (s *Service) known(folder string) (found model.Found, source string, err error) {
	all, err := s.matches.All()
	if err != nil {
		return found, "", err
	}
	found, ok := all[folder]
	if !ok {
		return found, "", ErrNoFolder
	}
	sources, err := s.matches.Sources()
	return found, sources[path.Base(folder)], err
}

// lookup is Harmony's page for an album: by the shop's address, else by its
// barcode at the shops Harmony asks by default.
func lookup(source, barcode string) string {
	if source != "" {
		return harmony + "?" + url.Values{"url": {source}}.Encode()
	}
	if barcode != "" && barcode != model.NoBarcode {
		return harmony + "?" + url.Values{"gtin": {barcode}, "category": {"default"}}.Encode()
	}
	return ""
}

// Open makes a draft of a folder unless there is one.
func (s *Service) Open(folder string) error {
	page, err := s.Page(folder)
	if err != nil || page.There || page.Working {
		return err
	}
	return s.AskRead(folder)
}

// AskRead queues reading the files anew; what the owner changed is lost.
func (s *Service) AskRead(folder string) error {
	if _, _, err := s.known(folder); err != nil {
		return err
	}
	if s.queue.Busy(runRead, folder) {
		return nil
	}
	return s.add(runRead, folder, s.read)
}

// Keep says that the draft fits the files as they are now.
func (s *Service) Keep(folder string) error {
	found, _, err := s.known(folder)
	if err != nil {
		return err
	}
	return s.drafts.SetFiles(path.Base(folder), found.Files, found.Bytes)
}

func (s *Service) add(kind jobs.Kind, folder string, run func(context.Context, string) error) error {
	if !s.queue.Serving() {
		return ErrReadOnly
	}
	return s.queue.Add(jobs.Job{Kind: kind, Key: folder, Run: func(ctx context.Context) error { return run(ctx, folder) }})
}

func (s *Service) read(ctx context.Context, folder string) error {
	listed, _, err := s.known(folder)
	if err != nil {
		return err
	}
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return err
	}
	if err := s.dropStale(folder); err != nil {
		return err
	}
	if err := s.drafts.Set(path.Base(folder), fromFiles(found), time.Now()); err != nil {
		return err
	}
	if err := s.drafts.SetFiles(path.Base(folder), listed.Files, listed.Bytes); err != nil {
		return err
	}
	return s.add(runCheck, folder, s.check)
}

// dropStale forgets the sources of a draft made of other files: they may
// tell of another album, and each becomes a link in the entry.
func (s *Service) dropStale(folder string) error {
	page, err := s.Page(folder)
	if err != nil || !page.Stale {
		return err
	}
	return errors.Join(s.Forget(folder, placeDiscogs), s.Forget(folder, placeVGMdb))
}

// check asks MusicBrainz for the album by its barcode, its page and its
// names (H-06), each release once. The draft may change meanwhile: then the
// answer does not count, and the check queued with the change asks anew.
func (s *Service) check(ctx context.Context, folder string) error {
	page, err := s.Page(folder)
	if err != nil || !page.There || !page.Checked.IsZero() {
		return err
	}

	var known []model.Candidate
	keep := func(found []model.Candidate, err error) error {
		for _, c := range found {
			if !slices.ContainsFunc(known, func(k model.Candidate) bool { return k.ReleaseID == c.ReleaseID }) {
				known = append(known, c)
			}
		}
		return err
	}
	if page.Barcode != "" && page.Barcode != model.NoBarcode {
		if err := keep(s.source.ByBarcode(ctx, page.Barcode)); err != nil {
			return err
		}
	}
	if page.Source != "" {
		if err := keep(s.source.ByAddress(ctx, page.Source)); err != nil {
			return err
		}
	}
	if page.Title != "" && page.Artist != "" {
		if err := keep(s.source.Search(ctx, model.Query{Artist: page.Artist, Album: page.Title})); err != nil {
			return err
		}
	}
	return s.drafts.SetKnown(path.Base(folder), page.Draft, known, time.Now())
}

// Save keeps what the owner made of the draft and has MusicBrainz asked
// again. The number of discs and tracks, their lengths and the pictures
// come from the files and stay.
func (s *Service) Save(folder string, draft model.Draft) error {
	page, err := s.Page(folder)
	if err != nil {
		return err
	}
	if !page.There {
		return ErrNoDraft
	}
	if err := fit(&draft, page.Draft); err != nil {
		return err
	}
	if err := s.drafts.Change(path.Base(folder), draft); err != nil {
		return err
	}
	return s.add(runCheck, folder, s.check)
}

// fit checks a draft and takes over what comes from the files.
func fit(draft *model.Draft, before model.Draft) error {
	if draft.Date != "" && date(draft.Date) != draft.Date {
		return fmt.Errorf("%w: date %q, need 2026, 2026-12 or 2026-12-23", ErrDraft, draft.Date)
	}
	if draft.Country != "" && country(draft.Country) == "" {
		return fmt.Errorf("%w: country %q, need two letters", ErrDraft, draft.Country)
	}
	draft.Country = country(draft.Country)
	if draft.Barcode != "" && !strings.EqualFold(draft.Barcode, model.NoBarcode) {
		clean := digits(draft.Barcode)
		if clean == "" {
			return fmt.Errorf("%w: barcode %q, need 8 to 14 digits or %q", ErrDraft, draft.Barcode, model.NoBarcode)
		}
		draft.Barcode = clean
	}
	draft.Barcode = strings.ToLower(draft.Barcode)
	draft.Kind = spelled(Kinds, draft.Kind)
	draft.Secondary = slices.DeleteFunc(draft.Secondary, func(kind string) bool { return !slices.Contains(Secondary, kind) })

	if len(draft.Discs) != len(before.Discs) {
		return fmt.Errorf("%w: %d discs of %d", ErrDraft, len(draft.Discs), len(before.Discs))
	}
	for i := range draft.Discs {
		tracks, old := draft.Discs[i].Tracks, before.Discs[i].Tracks
		if len(tracks) != len(old) {
			return fmt.Errorf("%w: %d tracks of %d", ErrDraft, len(tracks), len(old))
		}
		for j := range tracks {
			tracks[j].Length = old[j].Length
		}
	}
	draft.Pictures = before.Pictures
	return nil
}

// Seed is MusicBrainz' form for the draft; back is the address the owner is
// led to after entering it.
func (p Page) Seed(back string) []model.SeedField {
	return musicbrainz.Seed(p.Draft, p.Links(), back)
}

// Note is what the entry tells other editors.
func (p Page) Note() string {
	seed := p.Seed("")
	return seed[slices.IndexFunc(seed, func(f model.SeedField) bool { return f.Name == musicbrainz.NoteField })].Value
}

// Links are the pages the entry links to: where the album comes from and each
// source.
func (p Page) Links() []string {
	var pages []string
	if p.Source != "" {
		pages = append(pages, p.Source)
	}
	for _, source := range p.Sources {
		if !slices.Contains(pages, source.Address) {
			pages = append(pages, source.Address)
		}
	}
	return pages
}

// Entered is the ID MusicBrainz led back with, or "" if it is none.
func Entered(query url.Values) string {
	if id := query.Get(musicbrainz.ReturnedID); musicbrainz.ValidID(id) {
		return id
	}
	return ""
}

// ErrAddress means the address is not that of a release at Discogs.
var ErrAddress = discogs.ErrAddress

// FormURL takes the fields of Seed.
const FormURL = musicbrainz.SeedURL
