package prepare

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// mostReported is how many releases of a search a report keeps.
const mostReported = 10

// proposedBy maps each track to the tags proposed for it.
func proposedBy(tracks []model.Track, release []model.ReleaseTrack) map[model.Place]model.Tags {
	out := map[model.Place]model.Tags{}
	for i, track := range tracks {
		out[track.Place] = maps.Clone(release[i].Tags)
	}
	return out
}

// decided is what a preview was made of, as far as its report tells it.
type decided struct {
	searched []model.Candidate // the releases of the search, best first
	release  string            // the one taken, "" for none
	origin   model.ChangeOrigin
	proposed map[model.Place]model.Tags // by track, as MusicBrainz proposed them
	wishes   []plan.Wish
	terms    terms
	sides    []plan.Side
	made     newFiles
	album    *joined
	noGenres string // why asking for genres failed, or ""
}

// reportOf says why the import takes its release and where each field comes from (#291).
func (p *Planner) reportOf(by decided) *model.ImportReport {
	out := &model.ImportReport{Why: why(by), Fields: p.fieldsOf(by), Archive: by.made.cover, NoGenres: by.noGenres}
	for _, c := range by.searched {
		if len(out.Candidates) < mostReported {
			out.Candidates = append(out.Candidates, reported(c))
		}
		if c.ReleaseID == by.release {
			chosen := reported(c)
			out.Chosen = &chosen
		}
	}
	if out.Chosen == nil && by.release != "" && len(by.wishes) > 0 {
		c := described(model.Candidate{ReleaseID: by.release}, by.proposed[by.wishes[0].Track.Place])
		c.Artist = wrkit.Get(by.proposed[by.wishes[0].Track.Place], model.TagAlbumArtist)
		chosen := reported(c)
		out.Chosen = &chosen
	}
	return out
}

func why(by decided) model.Choice {
	if by.release == "" {
		if IsBootleg(by.terms.folder) {
			return model.ChoiceBootleg
		}
		return model.ChoiceOwnTags
	}

	at := slices.IndexFunc(by.searched, func(c model.Candidate) bool { return c.ReleaseID == by.release })
	switch {
	case by.origin != model.OriginAuto && at < 0:
		return model.ChoiceEntered
	case by.origin != model.OriginAuto:
		return model.ChoicePicked
	case at >= 0 && by.searched[at].Named:
		return model.ChoiceNamed
	case at >= 0 && by.searched[at].Preferred:
		return model.ChoicePreferred
	}
	return model.ChoiceSure
}

// releaseIDOf is the ID an import was asked for, which may be an address.
func releaseIDOf(asked string) string {
	if id, ok := musicbrainz.ReleaseID(asked); ok {
		return id
	}
	return asked
}

func reported(c model.Candidate) model.ReportRelease {
	out := model.ReportRelease{ID: c.ReleaseID, Title: c.Title, Artist: c.Artist, Year: c.Year, Country: c.Country,
		Format: c.Format, Missing: c.Missing}
	if c.Unscored == "" {
		out.Percent = match.Percent(c.Match)
	}
	for _, reason := range []struct {
		is  bool
		key model.Reason
	}{
		{c.BySource, model.ReasonSource}, {c.ByFingerprint, model.ReasonFingerprint}, {c.Wide, model.ReasonWide},
		{c.Untold, model.ReasonUntold}, {c.Tied, model.ReasonTied}, {c.Named, model.ReasonNamed}, {c.Preferred, model.ReasonPreferred},
		{c.Unscored != "", model.ReasonUnscored},
	} {
		if reason.is {
			out.Reasons = append(out.Reasons, reason.key)
		}
	}
	return out
}

// sources collects the source of each field, track by track.
type sources struct {
	tracks int
	found  map[string][]model.FieldFrom
}

func (s *sources) add(field string, track string, from model.FieldSource, detail string) {
	list := s.found[field]
	at := slices.IndexFunc(list, func(f model.FieldFrom) bool { return f.Source == from && f.Detail == detail })
	if at < 0 {
		at = len(list)
		list = append(list, model.FieldFrom{Source: from, Detail: detail})
	}
	// Two files of lyrics of one track, "1.lrc" and "1.txt", name it once.
	if !slices.Contains(list[at].Tracks, track) {
		list[at].Tracks = append(list[at].Tracks, track)
	}
	s.found[field] = list
}

// all are the fields by name. A field all tracks have from one source names no track.
func (s *sources) all() []model.FieldOrigin {
	var out []model.FieldOrigin
	for _, name := range slices.Sorted(maps.Keys(s.found)) {
		list := s.found[name]
		if len(list) == 1 && len(list[0].Tracks) == s.tracks {
			list[0].Tracks = nil
		}
		out = append(out, model.FieldOrigin{Name: name, From: list})
	}
	return out
}

// fieldsOf is where the tags, the cover and the lyrics of an import come from.
func (p *Planner) fieldsOf(by decided) []model.FieldOrigin {
	out := &sources{tracks: len(by.wishes), found: map[string][]model.FieldFrom{}}
	texts := map[string]string{} // path of a track without extension → its label
	for i, wish := range by.wishes {
		label := trackLabel(i, plan.Merge(wish.Track.Tags, wish.Tags))
		texts[strings.ToLower(strings.TrimSuffix(wish.Path, path.Ext(wish.Path)))] = label
		p.tagSources(out, label, wish, by)
	}
	fileSources(out, texts, by)
	return out.all()
}

// trackLabel names a track by its number, "2.3" on a second disc.
func trackLabel(i int, tags model.Tags) string {
	number := wrkit.Number(tags, model.TagTrack)
	if number <= 0 {
		number = i + 1
	}
	if disc := wrkit.Number(tags, model.TagDisc); disc > 1 {
		return strconv.Itoa(disc) + "." + strconv.Itoa(number)
	}
	return strconv.Itoa(number)
}

// compared is what one track is compared with to tell the sources of its tags.
type compared struct {
	had, final, proposed model.Tags
	ruled                model.Tags // what the rules make of the proposal
	kept                 []string   // tags the owner protected
	old                  protected  // with their values in the album there
	removed              model.Tags // tags a rule always clears
	release              string
}

// tagSources adds the source of each tag of one track, by comparing what the
// file had, what was proposed, what the rules made of that and what it gets.
func (p *Planner) tagSources(out *sources, label string, wish plan.Wish, by decided) {
	had, proposed := wish.Track.Tags, by.proposed[wish.Track.Place]
	of := compared{had: had, final: plan.Merge(had, wish.Tags), proposed: proposed, release: by.release,
		old: by.terms.kept, removed: p.rules.Tags.Wish(nil, nil),
		ruled: plan.Merge(had, p.wanted(wish.Track, maps.Clone(proposed), by.terms))}
	for _, field := range by.terms.kept.tags {
		of.kept = append(of.kept, plan.KeptNames(field)...)
	}

	names := slices.Collect(maps.Keys(of.final))
	names = append(names, slices.Collect(maps.Keys(had))...)
	// An old spelling is the same field: "YEAR" is "DATE".
	for i, name := range names {
		names[i] = plan.TagKey(name)
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if len(wrkit.Values(of.final, name)) > 0 || len(wrkit.Values(had, name)) > 0 {
			out.add(name, label, of.source(name), "")
		}
	}
}

// source is where the value a tag gets, or its removal, comes from.
func (c compared) source(name string) model.FieldSource {
	now, was := wrkit.Values(c.final, name), wrkit.Values(c.had, name)
	offered, isOffered := c.proposed[name]
	protected := slices.ContainsFunc(c.kept, func(k string) bool { return plan.SameTag(k, name) })
	switch {
	case protected && c.fromOld(name, now):
		return model.SrcOwner
	case len(now) == 0 && isOffered && len(offered) == 0:
		return model.SrcMusicBrainz
	case len(now) == 0:
		return c.removedBy(name)
	case slices.Equal(now, offered):
		return c.proposer()
	case slices.Equal(now, was) && (protected || len(offered) == 0):
		return model.SrcFile // if protected: the album there lacks it
	case slices.Equal(now, was):
		return model.SrcRule // a rule kept it against the proposal
	case measured(name):
		return model.SrcMeasured
	case name == model.TagGenre && len(wrkit.Values(c.ruled, name)) == 0:
		return model.SrcLastFM
	}
	return model.SrcRule
}

// proposer is who proposed the tags: without a release the album is a bootleg.
func (c compared) proposer() model.FieldSource {
	if c.release == "" {
		return model.SrcBootleg
	}
	return model.SrcMusicBrainz
}

// removedBy says who takes a tag away: a rule, or the measuring, which clears
// loudness that no longer holds.
func (c compared) removedBy(name string) model.FieldSource {
	if _, ruled := c.removed[name]; measured(name) && !ruled {
		return model.SrcMeasured
	}
	return model.SrcRule
}

// fromOld says whether values are those of the album there, under this name
// or the other of its two, e.g. "ARTIST" and "ARTISTS".
func (c compared) fromOld(name string, values []string) bool {
	return len(values) > 0 && slices.ContainsFunc(plan.KeptNames(name), func(other string) bool {
		return slices.Equal(values, c.old.valuesFor(other, c.final))
	})
}

// measured says whether a tag is one Kontor hears in the sound.
func measured(name string) bool {
	return name == model.TagTempo || name == model.TagKey || strings.HasPrefix(name, "REPLAYGAIN_") || strings.HasPrefix(name, "R128_")
}

// fileSources adds where the cover and the files of lyrics come from.
func fileSources(out *sources, texts map[string]string, by decided) {
	stem := func(file string) string { return strings.ToLower(strings.TrimSuffix(file, path.Ext(file))) }
	cover := func(from model.FieldSource, detail string) {
		out.found[model.FieldCover] = []model.FieldFrom{{Source: from, Detail: detail}}
	}
	if by.album.hasCover() {
		cover(model.SrcThere, "")
	}
	for _, side := range by.sides {
		if model.IsCover(side.Path) {
			cover(model.SrcFolder, path.Base(side.From.Rel))
		}
		if label, ok := texts[stem(side.Path)]; ok && lyricExts[strings.ToLower(path.Ext(side.Path))] {
			out.add(model.FieldLyrics, label, model.SrcFolder, "")
		}
	}
	for _, file := range by.made.written {
		if model.IsCover(file.Path) {
			from := model.SrcEmbedded
			if by.made.cover == model.ArchiveFound {
				from = model.SrcArchive
			}
			cover(from, "")
		}
		if source, ok := by.made.lyrics[file.Path]; ok {
			out.add(model.FieldLyrics, texts[stem(file.Path)], model.SrcLyrics, string(source))
		}
	}
}
