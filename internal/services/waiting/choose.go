package waiting

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"kontor/internal/drivers/discogs"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

const (
	runDiscogs jobs.Kind = "waiting.discogs"

	placeDiscogs = "Discogs"

	secondary Field = "secondary"
)

// Field names a part of a draft the owner can take from a source (H-05).
type Field string

// field reads and writes a part of a draft as lines, one for each value.
// Where the lines are the discs or tracks of the files their number is fixed.
type field struct {
	name Field
	get  func(model.Draft) []string
	set  func(*model.Draft, []string)
}

var fields = []field{
	single("title", func(d *model.Draft) *string { return &d.Title }),
	single("artist", func(d *model.Draft) *string { return &d.Artist }),
	single("kind", func(d *model.Draft) *string { return &d.Kind }),
	{secondary, func(d model.Draft) []string { return d.Secondary }, func(d *model.Draft, lines []string) { d.Secondary = lines }},
	single("date", func(d *model.Draft) *string { return &d.Date }),
	single("country", func(d *model.Draft) *string { return &d.Country }),
	single("barcode", func(d *model.Draft) *string { return &d.Barcode }),
	single("label", func(d *model.Draft) *string { return &d.Label }),
	single("catalog", func(d *model.Draft) *string { return &d.CatalogNumber }),
	each("formats", discs, func(d *model.DraftDisc) *string { return &d.Format }),
	each("numbers", tracks, func(t *model.DraftTrack) *string { return &t.Number }),
	each("tracks", tracks, func(t *model.DraftTrack) *string { return &t.Title }),
	each("artists", tracks, func(t *model.DraftTrack) *string { return &t.Artist }),
}

// single is a part with one value.
func single(name Field, at func(*model.Draft) *string) field {
	return field{name,
		func(d model.Draft) []string { return []string{*at(&d)} },
		func(d *model.Draft, lines []string) { *at(d) = lines[0] }}
}

// each is a part with one value for each disc or track.
func each[T any](name Field, list func(*model.Draft) []*T, at func(*T) *string) field {
	return field{name,
		func(d model.Draft) []string {
			var out []string
			for _, item := range list(&d) {
				out = append(out, *at(item))
			}
			return out
		},
		func(d *model.Draft, lines []string) {
			for i, item := range list(d) {
				*at(item) = lines[i]
			}
		}}
}

func discs(d *model.Draft) []*model.DraftDisc {
	var out []*model.DraftDisc
	for i := range d.Discs {
		out = append(out, &d.Discs[i])
	}
	return out
}

func tracks(d *model.Draft) []*model.DraftTrack {
	var out []*model.DraftTrack
	for i := range d.Discs {
		for j := range d.Discs[i].Tracks {
			out = append(out, &d.Discs[i].Tracks[j])
		}
	}
	return out
}

// Choice is a part of the draft that a source has otherwise.
type Choice struct {
	Field   Field
	Options []Option // the first is the draft as it is
}

// Option is one way to fill the part.
type Option struct {
	Sources []string // all that say so; none: only the draft
	Lines   []string
}

// fits says whether a source has a value for this part, as many as the
// files have discs or tracks.
func (f field) fits(have, offer []string) bool {
	if !slices.ContainsFunc(offer, func(line string) bool { return line != "" }) {
		return false
	}
	return f.name == secondary || len(have) == len(offer)
}

// same says whether two values say the same; the further kinds have no order.
func (f field) same(a, b []string) bool {
	if f.name == secondary {
		a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	}
	return slices.Equal(a, b)
}

// choices lists what the sources say otherwise than the draft.
func choices(draft model.Draft, sources []model.DraftSource) []Choice {
	var out []Choice
	for _, f := range fields {
		have := f.get(draft)
		options := []Option{{Lines: have}}
		for _, source := range sources {
			offer := f.get(source.Draft)
			if !f.fits(have, offer) {
				continue
			}
			i := slices.IndexFunc(options, func(o Option) bool { return f.same(o.Lines, offer) })
			if i < 0 {
				i = len(options)
				options = append(options, Option{Lines: offer})
			}
			options[i].Sources = append(options[i].Sources, source.Name())
		}
		if len(options) > 1 {
			out = append(out, Choice{Field: f.name, Options: options})
		}
	}
	return out
}

// Take puts parts of the sources into the draft: which source for which
// field. A field that is not named stays.
func (s *Service) Take(folder string, from map[Field]string) error {
	page, err := s.Page(folder)
	if err != nil {
		return err
	}
	if !page.There {
		return ErrNoDraft
	}
	draft := page.Draft
	for _, f := range fields {
		name := from[f.name]
		if name == "" {
			continue
		}
		i := slices.IndexFunc(page.Sources, func(source model.DraftSource) bool { return source.Name() == name })
		if i < 0 {
			return fmt.Errorf("%w: no source %q", ErrDraft, name)
		}
		lines := f.get(page.Sources[i].Draft)
		if !f.fits(f.get(draft), lines) {
			return fmt.Errorf("%w: %s has no %s that fit", ErrDraft, name, f.name)
		}
		f.set(&draft, lines)
	}
	return s.Save(folder, draft)
}

// Forget removes a source from the draft; what was taken from it stays.
func (s *Service) Forget(folder, place string) error {
	if _, _, err := s.known(folder); err != nil {
		return err
	}
	return s.drafts.SetSources(path.Base(folder), place, nil)
}

// Releases is Discogs.
type Releases interface {
	Release(ctx context.Context, id int64) (model.Draft, string, error)
}

// UseDiscogs offers Discogs as a source.
func (s *Service) UseDiscogs(source Releases) { s.discogs = source }

// AskDiscogs queues reading a release of Discogs by its address.
func (s *Service) AskDiscogs(folder, address string) error {
	if s.discogs == nil {
		return ErrNoDiscogs
	}
	id, err := discogs.ID(strings.TrimSpace(address))
	if err != nil {
		return err
	}
	if _, _, err := s.known(folder); err != nil {
		return err
	}
	return s.add(runDiscogs, folder, func(ctx context.Context, folder string) error {
		draft, address, err := s.discogs.Release(ctx, id)
		if err != nil {
			return err
		}
		return s.keep(folder, placeDiscogs, []model.DraftSource{{Place: placeDiscogs, Address: address, Draft: draft}})
	})
}

// keep stores what a place says, in the form a draft has.
func (s *Service) keep(folder, place string, sources []model.DraftSource) error {
	for i := range sources {
		clean(&sources[i].Draft)
	}
	return s.drafts.SetSources(path.Base(folder), place, sources)
}

// maxText is how long one value may be, in characters.
const maxText = 1000

// clean drops of a foreign draft what no entry takes: a date that is none,
// line breaks, endless text.
func clean(d *model.Draft) {
	for _, f := range fields {
		lines := slices.Clone(f.get(*d))
		for i, line := range lines {
			text := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(line, "")), " "))
			lines[i] = string(text[:min(len(text), maxText)])
		}
		f.set(d, lines)
	}
	d.Date, d.Country, d.Barcode, d.Kind = date(d.Date), country(d.Country), digits(d.Barcode), spelled(Kinds, d.Kind)
}
