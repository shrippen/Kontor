package fetch

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
)

// progressEvery is how often at most the progress goes into the database.
const progressEvery = time.Second

// wantedQuality is asked for when a hit names none.
const wantedQuality = model.QualityLossless

// outcome is what became of one plugin's turn.
type outcome int

const (
	skipped outcome = iota // nothing was loaded
	broke                  // loading failed
	kept                   // loaded, but it failed the check: files are held
	handed                 // in the inbox
	stopped                // no other plugin would do better
)

// turn is the result of one plugin's turn.
type turn struct {
	outcome outcome
	reasons []model.Flaw
}

func skip(flaw model.Flaw) turn { return turn{skipped, []model.Flaw{flaw}} }

// run asks the plugins of a download one after the other until one delivers,
// and stores what became of it. A run that was cut short goes on after the
// plugins that had their turn, if files are held.
func (s *Service) run(ctx context.Context, d model.Download) {
	names := []string{d.Plugin}
	if d.Plugin == "" {
		names = s.inOrder()
	}
	state := model.DownloadHeld
	if d.Note.Held == "" {
		state, d.Note = model.DownloadFailed, model.DownloadNote{Anyway: d.Note.Anyway}
		s.drop(d.ID) // of an earlier try
	}
	names = slices.DeleteFunc(names, func(name string) bool { return blames(d.Note, name) })

	for _, name := range names {
		got := s.attempt(ctx, &d, name)
		// Paused, deleted or the program ends: the state is set elsewhere.
		if ctx.Err() != nil && got.outcome != handed {
			return
		}
		for i := range got.reasons {
			got.reasons[i].Plugin = name
		}
		d.Note.Reasons = append(d.Note.Reasons, got.reasons...)
		state = after(state, got)
		if got.outcome == handed || got.outcome == stopped {
			break
		}
	}
	if len(names) == 0 && state != model.DownloadHeld {
		d.Note.Reasons = []model.Flaw{{Kind: model.FlawUnusable}}
	}

	d.State, d.Ended = state, time.Now()
	if state != model.DownloadHeld {
		s.drop(d.ID)
	}
	if err := s.store(d); err != nil {
		slog.Error("store a download", "id", d.ID, "err", err)
	}
	slog.Info("download ended", "id", d.ID, "state", d.State)
}

// after is the state of the download after one more turn: once held it stays
// so until a plugin brings a whole album.
func after(before model.DownloadState, got turn) model.DownloadState {
	switch got.outcome {
	case handed:
		return model.DownloadDone
	case kept:
		return model.DownloadHeld
	case stopped:
		// A failed handover keeps the files.
		if got.reasons[0].Kind == model.FlawHandover {
			return model.DownloadHeld
		}
	}
	return before
}

// attempt is the turn of one plugin. It fills names d lacks from the hit.
func (s *Service) attempt(ctx context.Context, d *model.Download, name string) turn {
	src, ok := s.usable(name)
	if !ok {
		return skip(model.Flaw{Kind: model.FlawUnusable})
	}
	access, err := s.access(src)
	if err != nil {
		return skip(model.Flaw{Kind: model.FlawKey})
	}

	hit, found, err := s.hit(ctx, src, access, *d)
	if err != nil {
		return skip(pluginFlaw(err, d.URL))
	}
	if !found {
		return skip(model.Flaw{Kind: model.FlawNoHit})
	}
	fill(d, hit)

	if folder, owned, err := s.owned(*d, hit); err != nil {
		return skip(model.Flaw{Kind: model.FlawPlugin, Text: short(err.Error())})
	} else if owned {
		return turn{stopped, []model.Flaw{{Kind: model.FlawHave, File: folder}}}
	}
	if err := s.downloads.Update(*d); err != nil {
		slog.Error("store a download", "id", d.ID, "err", err)
	}
	return s.load(ctx, d, src, access, hit)
}

// hit is what the plugin is to fetch: what the owner chose, else the first
// release of a search that fits.
func (s *Service) hit(ctx context.Context, src *source, access plugin.Access, d model.Download) (plugin.Release, bool, error) {
	if d.Ref != "" {
		return plugin.Release{Ref: d.Ref, Tracks: d.Tracks, Quality: string(d.Release)}, true, nil
	}

	query := plugin.Query{Artist: d.Artist, Title: d.Title, Barcode: d.Barcode, Tracks: d.Tracks}
	if d.URL != "" {
		query = plugin.Query{URL: d.URL}
	}
	releases, err := src.plugin.Search(ctx, access, query)
	if err != nil {
		return plugin.Release{}, false, err
	}
	for _, release := range releases {
		if release.Ref != "" && fits(d, release) {
			return release, true, nil
		}
	}
	return plugin.Release{}, false, nil
}

// fits says whether a release is the album wanted: same names or barcode,
// and the number of tracks, where both say it. An address names its album.
func fits(d model.Download, release plugin.Release) bool {
	if d.URL != "" {
		return true
	}
	if d.Tracks > 0 && release.Tracks > 0 && d.Tracks != release.Tracks {
		return false
	}
	if d.Barcode != "" && d.Barcode == release.Barcode {
		return true
	}
	return checks.SameName(d.Artist, release.Artist) && checks.SameName(d.Title, release.Title)
}

// fill takes from the hit what the download does not say.
func fill(d *model.Download, hit plugin.Release) {
	if d.Artist == "" {
		d.Artist = short(hit.Artist)
	}
	if d.Title == "" {
		d.Title = short(hit.Title)
	}
	d.Release = qualityOf(hit.Quality)
}

// ascending are the qualities a plugin may name, the worst first.
var ascending = []model.Quality{model.QualityLossy, model.QualityLossless, model.QualityHiRes}

// ordered is the quality to order, which is also compared with the library:
// what the hit has, but no more than was wished for.
func ordered(d model.Download) model.Quality {
	wished, has := slices.Index(ascending, d.Quality), slices.Index(ascending, d.Release)
	switch {
	case wished < 0 && has < 0:
		return wantedQuality
	case wished < 0 || has >= 0 && has < wished:
		return d.Release
	}
	return d.Quality
}

// qualityOf reads what a plugin calls a quality; "" if Kontor knows it not.
func qualityOf(text string) model.Quality {
	switch q := model.Quality(text); q {
	case model.QualityLossy, model.QualityLossless, model.QualityHiRes:
		return q
	}
	return ""
}

// owned returns the folder of the library that has this album (P-07).
func (s *Service) owned(d model.Download, hit plugin.Release) (string, bool, error) {
	// Without a title there is nothing to compare.
	if d.Note.Anyway || d.Title == "" {
		return "", false, nil
	}
	cards, err := s.cards()
	if err != nil {
		return "", false, err
	}
	sought := checks.Sought{Artist: d.Artist, Title: d.Title, Tracks: max(d.Tracks, hit.Tracks), Quality: ordered(d)}
	folder, owned := checks.Owned(cards, sought)
	return folder, owned, nil
}

// cards are the albums of the library, each also under the artist names its
// release credits: sought may be any of them.
func (s *Service) cards() ([]model.Card, error) {
	cards, err := s.albums.Cards()
	if err != nil {
		return nil, err
	}
	credited, err := s.albums.Credited()
	if err != nil {
		return nil, err
	}

	for _, card := range cards {
		for _, name := range credited[card.Folder] {
			if name == card.Artist {
				continue
			}
			other := card
			other.Artist = name
			cards = append(cards, other)
		}
	}
	return cards, nil
}

// load fetches, checks and hands over. One fetch of a plugin at a time
// (P-04).
func (s *Service) load(ctx context.Context, d *model.Download, src *source, access plugin.Access, hit plugin.Release) turn {
	select {
	case src.slot <- struct{}{}:
		defer func() { <-src.slot }()
	case <-ctx.Done():
		return turn{outcome: skipped}
	}

	dir, err := s.staging.Make(d.ID)
	if err != nil {
		return turn{broke, []model.Flaw{{Kind: model.FlawPlugin, Text: short(err.Error())}}}
	}
	defer s.dropFresh(d.ID)
	order := plugin.Order{Ref: hit.Ref, Quality: string(ordered(*d)), Dir: dir}
	got, err := src.plugin.Fetch(ctx, access, order, s.progress(d.ID))
	if err != nil {
		return turn{broke, []model.Flaw{pluginFlaw(err, d.URL)}}
	}

	expected := d.Tracks
	if expected == 0 {
		expected = hit.Tracks
	}
	if expected <= 0 {
		expected = got.Files
	}
	flaws, err := s.check(ctx, s.staging.Fresh(d.ID), expected)
	if err != nil {
		return turn{broke, []model.Flaw{{Kind: model.FlawPlugin, Text: short(err.Error())}}}
	}
	if len(flaws) > 0 {
		return s.hold(d, src.plugin.Name, got.SourceURL, flaws)
	}

	if !s.seal(ctx, d.ID) {
		return turn{outcome: skipped}
	}
	if err := s.keepFiles(d, src.plugin.Name, got.SourceURL, nil); err != nil {
		return turn{broke, []model.Flaw{{Kind: model.FlawPlugin, Text: short(err.Error())}}}
	}
	if d.Folder, err = s.handOver(*d); err != nil {
		slog.Error("hand a download to the inbox", "id", d.ID, "err", err)
		return turn{stopped, []model.Flaw{{Kind: model.FlawHandover, Text: short(err.Error())}}}
	}
	return turn{outcome: handed}
}

// hold keeps what failed the check for the owner. Of several the first
// stays, unless it cannot be handed over.
func (s *Service) hold(d *model.Download, name, from string, flaws []model.Flaw) turn {
	if d.Note.Held != "" && handable(d.Note) {
		return turn{kept, flaws}
	}
	if err := s.keepFiles(d, name, from, flaws); err != nil {
		return turn{broke, append(flaws, model.Flaw{Kind: model.FlawPlugin, Text: short(err.Error())})}
	}
	return turn{kept, flaws}
}

// keepFiles puts what a plugin just loaded in place of what is held. Its
// flaws are stored at once: the run may be cut short before it ends.
func (s *Service) keepFiles(d *model.Download, name, from string, flaws []model.Flaw) error {
	if err := s.staging.Keep(d.ID); err != nil {
		return err
	}
	d.Note.Held, d.Note.Source = name, model.WithoutKeys(address(from))
	stored := d.Note
	stored.Reasons = slices.Clone(d.Note.Reasons)
	for _, flaw := range flaws {
		flaw.Plugin = name
		stored.Reasons = append(stored.Reasons, flaw)
	}
	return s.downloads.Note(d.ID, stored)
}

// blames says whether a note has a flaw of a plugin.
func blames(note model.DownloadNote, name string) bool {
	return slices.ContainsFunc(note.Reasons, func(f model.Flaw) bool { return f.Plugin == name })
}

func (s *Service) dropFresh(id int64) {
	if err := s.staging.DropFresh(id); err != nil {
		slog.Error("remove what a plugin loaded", "id", id, "err", err)
	}
}

// pluginFlaw keeps the start of what a plugin said; the driver hid its
// secrets already, a key in the address the owner gave is hidden here.
func pluginFlaw(err error, address string) model.Flaw {
	// Before it is cut short: half a key would be missed.
	said := short(model.HideKeys(err.Error(), address))
	if !errors.Is(err, context.Canceled) {
		slog.Warn("a plugin failed", "err", said)
	}
	return model.Flaw{Kind: model.FlawPlugin, Text: said}
}

// progress stores how far a fetch is, at most once per progressEvery.
func (s *Service) progress(id int64) func(done, total int) {
	var last time.Time
	return func(done, total int) {
		if time.Since(last) < progressEvery {
			return
		}
		last = time.Now()
		if err := s.downloads.Progress(id, max(done, 0), max(total, 0)); err != nil {
			slog.Error("store the progress of a download", "id", id, "err", err)
		}
	}
}

// seal makes a run one that can no longer be paused or deleted, unless it
// was stopped already: what goes into the inbox goes whole.
func (s *Service) seal(ctx context.Context, id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	s.running[id] = nil
	return true
}
