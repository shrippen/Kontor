package albumcare

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Albums that are there twice (Z-08), found over the fingerprints as they are
// now; checks.Spares says which of two stays:
//
//	AskTwice ─► job: Many with Pairs ─► the owner picks, sees them once more
//	AskRemove ─► job: per pick: both still as shown? ─► change (twice_run.go)

// ForTwice is a run that puts albums that are there twice in the trash.
const ForTwice Purpose = "twice"

// Pair is two albums of which one may go.
type Pair struct {
	Gone, Stays Side
	Why         checks.Why
	Either      bool // Stays may go instead: nothing is missing either way
	TakesBetter bool // Gone is damaged and has a sound title in a better version
	Titles      []Versions
}

// Ahead says whether the rule proposes which goes, or leaves it to the owner.
func (p Pair) Ahead() bool { return p.Why != checks.ByOwner }

// Side is an album of a pair; its folders may be several discs.
type Side struct {
	Folders []string
	// Goes are the folders a removal takes, none inside another: the discs, or
	// the folders above them that are the album's own.
	Goes                 []string
	Beside               []Beside
	Title, Artist        string
	Year, Tracks         int
	Codecs               []string
	Bitrate              int // mean, kbit/s
	SampleRate, BitDepth int // the lowest of its tracks
	Length               time.Duration
	Compilation          bool
	Doubted              bool     // lossless files that look made from lossy ones (Z-10)
	Frayed               bool     // a title lacks its last moment
	Others               int      // files that are no audio, which go with it
	OtherNames           []string // of those
	Cover                bool
	Lyrics, Rated        int      // of what only it has: tracks
	Kept                 []string // and protected fields
	stamp                string
}

// Beside is what lies beside the discs of an album, in one folder above them.
type Beside struct {
	Folder string
	Whole  bool     // the folder goes, and these with it; else they stay
	Names  []string // of files, and of folders with a "/"
}

// Unsure is an album that looks to be there twice, and why none is proposed.
type Unsure struct {
	Folder, Other string   // the first folder of each
	Folders       []string // all of both
	Why           checks.Bar
}

// twin is an album as it is read for the search.
type twin struct {
	release checks.Release
	entries []model.Entry
	songs   []model.SongFile
	albums  []model.Album
	folders []string
	span    span
}

// span is what a removal of an album takes, see Side.
type span struct {
	goes   []string
	beside []Beside
	shut   bool // a folder above discs cannot be listed
}

const statusBootleg = "bootleg"

// UseRatings lets the search for double albums see the ratings players keep
// in MP3 files, which are no tags. Call it before the pages are served.
func (s *Service) UseRatings(rated func(path string) (bool, error)) { s.rated = rated }

// AskTwice queues looking for albums that are there twice.
func (s *Service) AskTwice() error {
	return s.ask(ForTwice, s.planTwice)
}

// planTwice reads the catalogue and the files of the albums that look alike.
func (s *Service) planTwice(ctx context.Context) (Many, error) {
	if err := s.lib.Identify(); err != nil {
		return Many{}, err
	}
	twins, err := s.alikeAlbums()
	if err != nil {
		return Many{}, err
	}
	releases := make([]checks.Release, len(twins))
	for i, one := range twins {
		releases[i] = one.release
	}
	spares, blocked := checks.Spares(releases)

	var out Many
	for _, one := range blocked {
		out.Unsure = append(out.Unsure, unsure(twins[one.Album], twins[one.Other], one.Bar))
	}
	looked := map[int]Side{}
	look := func(i int) (Side, bool, error) {
		if side, ok := looked[i]; ok {
			return side, side.stamp != "", nil
		}
		side, err := s.sideOf(ctx, twins[i])
		if err == nil {
			looked[i] = side
		}
		return side, side.stamp != "", err
	}
	for _, spare := range spares {
		gone, goneOK, err := look(spare.Gone)
		if err != nil {
			return out, err
		}
		stays, staysOK, err := look(spare.Stays)
		if err != nil {
			return out, err
		}
		if !goneOK || !staysOK {
			out.Unsure = append(out.Unsure, unsure(twins[spare.Gone], twins[spare.Stays], checks.BarChanged))
			continue
		}
		if err := s.setAlone(&gone, &stays, twins[spare.Gone], twins[spare.Stays]); err != nil {
			return out, err
		}
		titles, err := s.versions(twins[spare.Gone], twins[spare.Stays])
		if err != nil {
			return out, err
		}
		out.Pairs = append(out.Pairs, Pair{Gone: gone, Stays: stays, Titles: titles, Why: spare.Why, Either: spare.Either,
			TakesBetter: checks.TakesBetter(releases[spare.Gone], releases[spare.Stays])})
	}
	return out, nil
}

func unsure(a, b twin, why checks.Bar) Unsure {
	return Unsure{Folder: a.folders[0], Other: b.folders[0], Folders: slices.Concat(a.folders, b.folders), Why: why}
}

// alikeAlbums are the albums with a recording that another file has too.
func (s *Service) alikeAlbums() ([]twin, error) {
	songs, err := s.albums.Songs()
	if err != nil {
		return nil, err
	}
	sounds, err := s.sounds()
	if err != nil {
		return nil, err
	}
	byFolder := map[string][]model.SongFile{}
	for _, song := range songs {
		// Files at the top of the library are in no folder that could go.
		if song.Folder != "." && song.Folder != "" {
			byFolder[song.Folder] = append(byFolder[song.Folder], song)
		}
	}

	var parts []checks.Parts
	var folders []string
	for _, album := range checks.Together(slices.Collect(maps.Keys(byFolder))) {
		heard := func(folder string) bool {
			return slices.ContainsFunc(byFolder[folder], func(song model.SongFile) bool { return sounds[[2]string{folder, song.Name}] != 0 })
		}
		if slices.ContainsFunc(album.Folders, heard) {
			parts = append(parts, album)
			folders = append(folders, album.Folders...)
		}
	}
	if len(parts) == 0 {
		return nil, nil
	}
	tracks := map[string][]model.TrackRow{}
	err = s.albums.Tagged(folders, func(folder string, track model.TrackRow) { tracks[folder] = append(tracks[folder], track) })
	if err != nil {
		return nil, err
	}

	shut, err := s.albums.Shut()
	if err != nil {
		return nil, err
	}
	mark, err := s.marker()
	if err != nil {
		return nil, err
	}
	out := make([]twin, 0, len(parts))
	for _, album := range parts {
		one, err := s.twinOf(album, byFolder, tracks, sounds, shut)
		if err == nil {
			mark(&one)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// marker notes on an album what the nightly runs found of its files.
func (s *Service) marker() (func(*twin), error) {
	damaged, err := s.albums.Damaged()
	if err != nil {
		return nil, err
	}
	frayed, err := s.albums.Frayed()
	if err != nil {
		return nil, err
	}
	cuts, err := s.lib.Cutoffs(model.CutAll)
	if err != nil {
		return nil, err
	}
	return func(one *twin) {
		markDamaged(one, damaged)
		markFrayed(one, frayed)
		markDoubted(one, cuts)
	}, nil
}

// spanOf finds what a removal of these folders takes. The folder above a disc
// folder goes as a whole if it is the album's own and no other lies in it; else
// what lies in it stays and is told:
//
//	Ann/Sea/CD1, Ann/Sea/info.txt      ─► Ann/Sea
//	Ann/Sea, Ann/Sea/CD2               ─► Ann/Sea
//	Ann/CD1, Ann/CD2, Ann/artist.txt   ─► the two discs, artist.txt stays
//	Ann/Sea (Disc 1), Ann/Sea (Disc 2) ─► the two, what else is in Ann stays
func (s *Service) spanOf(one twin, shut model.Shut, discs checks.Discs) (span, error) {
	parts := outermost(one.folders)
	var above []string
	goes := slices.Clone(parts)
	for _, part := range parts {
		up, disc := path.Dir(part), checks.IsDisc(path.Base(part))
		if up == "." || !disc && len(parts) < 2 {
			continue
		}
		above = append(above, up)
		if !disc || !checks.OwnFolder(up, one.entries) || discs.May(up) || holds(up, shut) {
			continue
		}
		alone, err := s.alone(up, one.folders)
		if err != nil {
			return span{}, err
		}
		if alone && !s.halfWritten(up) {
			goes = append(goes, up)
		}
	}
	slices.Sort(goes)
	out := span{goes: outermost(slices.Compact(goes))}

	slices.Sort(above)
	for _, up := range slices.Compact(above) {
		beside, err := s.besideOf(up, parts, out.goes)
		if err != nil {
			return span{goes: parts, shut: true}, nil // told as BarShut
		}
		if len(beside.Names) > 0 {
			out.beside = append(out.beside, beside)
		}
	}
	return out, nil
}

// alone says whether a folder is no album and holds none but those of these.
func (s *Service) alone(folder string, albums []string) (bool, error) {
	_, err := s.albums.Get(folder)
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	below, err := s.albums.Below(folder)
	return !slices.ContainsFunc(below, func(inner string) bool { return !slices.Contains(albums, inner) }), err
}

// halfWritten says whether Kontor left a file in this folder or below that was
// never finished. No step takes such a file, so the folder would stay.
func (s *Service) halfWritten(folder string) bool {
	names, dirs, err := scan.Listed(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	left := func(name string) bool { return strings.HasPrefix(path.Base(name), model.OwnPrefix) }
	// An error is told by besideOf.
	return err == nil && (slices.ContainsFunc(names, left) || slices.ContainsFunc(dirs, s.halfWritten))
}

// besideOf names what lies in a folder above discs, but for them; of a folder
// that stays also but for what a removal takes anyway.
func (s *Service) besideOf(folder string, parts, goes []string) (Beside, error) {
	out := Beside{Folder: folder, Whole: slices.Contains(goes, folder)}
	if !out.Whole && slices.ContainsFunc(goes, func(up string) bool { return strings.HasPrefix(folder, up+"/") }) {
		return out, nil
	}
	names, dirs, err := scan.Listed(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return out, err
	}
	for _, dir := range dirs {
		taken := slices.Contains(parts, dir) || !out.Whole && (slices.Contains(goes, dir) || holds(dir, goes))
		if !taken {
			out.Names = append(out.Names, path.Base(dir)+"/")
		}
	}
	for _, name := range names {
		out.Names = append(out.Names, path.Base(name))
	}
	slices.Sort(out.Names)
	return out, nil
}

// holds says whether one of the folders lies in this one.
func holds(folder string, folders []string) bool {
	return slices.ContainsFunc(folders, func(inner string) bool { return strings.HasPrefix(inner, folder+"/") })
}

// outermost are the folders that lie in none of the others.
func outermost(folders []string) (out []string) {
	for _, folder := range folders {
		if !slices.ContainsFunc(folders, func(up string) bool { return strings.HasPrefix(folder, up+"/") }) {
			out = append(out, folder)
		}
	}
	return out
}

// linked says whether one of these folders is, lies behind or holds a link, or
// another file that is none: what a removal takes may then be needed elsewhere.
func (s *Service) linked(folders []string) bool {
	return slices.ContainsFunc(folders, func(folder string) bool {
		place := model.Place{Root: model.RootLibrary, Rel: folder}
		if at, err := scan.Obstacle(s.folders, place); err == nil && at != "" {
			return true
		}
		_, err := scan.Every(s.folders, place)
		return errors.Is(err, scan.ErrOdd)
	})
}

// sounds numbers the recordings that are there twice, by folder and name, from
// the prints as they are now; the page of doubles may be a night behind.
func (s *Service) sounds() (map[[2]string]int, error) {
	doubler := checks.NewDoubler()
	if err := s.albums.EachPrint(doubler.Add); err != nil {
		return nil, err
	}
	out := map[[2]string]int{}
	for i, group := range doubler.Groups() {
		for _, t := range group.Tracks {
			out[[2]string{t.Folder, t.Name}] = i + 1
		}
	}
	return out, nil
}

// twinOf is an album of one or more folders as the rule sees it.
func (s *Service) twinOf(parts checks.Parts, songs map[string][]model.SongFile, tracks map[string][]model.TrackRow, sounds map[[2]string]int, shut model.Shut) (twin, error) {
	out := twin{folders: parts.Folders}
	expected, told := 0, true
	for _, folder := range parts.Folders {
		album, err := s.albums.Get(folder)
		if err != nil {
			return out, err
		}
		out.albums = append(out.albums, album)
		out.entries = append(out.entries, model.Entry{Album: album, Tracks: tracks[folder]})
		expected, told = expected+album.Expected, told && album.Expected > 0
		out.release.Compilation = out.release.Compilation || checks.IsCompilation(album.Type, album.Artist)
		for _, song := range songs[folder] {
			out.songs = append(out.songs, song)
			out.release.Songs = append(out.release.Songs, songOf(song, sounds[[2]string{folder, song.Name}]))
		}
	}
	if told {
		out.release.Expected = expected
	}

	var err error
	discs := checks.DiscsOf(shut)
	if out.span, err = s.spanOf(out, shut, discs); err != nil {
		return out, err
	}
	out.release.Left = slices.ContainsFunc(out.span.goes, s.halfWritten)
	out.release.Barred, err = s.barred(parts, out, discs)
	return out, err
}

// markDamaged notes what the nightly check found: a file it could not read
// says nothing about the sound, but the album is not proposed.
func markDamaged(one *twin, damaged map[string][]model.Damaged) {
	for _, folder := range one.folders {
		for _, file := range damaged[folder] {
			if file.What == model.Unread {
				one.release.Barred = cmp.Or(one.release.Barred, checks.BarUnread)
				continue
			}
			one.release.Damaged = true
			named := func(song model.SongFile) bool { return song.Folder == folder && song.Name == file.File }
			if i := slices.IndexFunc(one.songs, named); i >= 0 {
				one.release.Songs[i].Damaged = true
			}
		}
	}
}

// markFrayed notes the songs that lack only their last moment.
func markFrayed(one *twin, frayed map[string][]model.Damaged) {
	for _, folder := range one.folders {
		for _, file := range frayed[folder] {
			named := func(song model.SongFile) bool { return song.Folder == folder && song.Name == file.File }
			if i := slices.IndexFunc(one.songs, named); i >= 0 {
				one.release.Songs[i].Frayed = true
			}
		}
	}
}

// markDoubted notes an album that looks made from lossy files.
func markDoubted(one *twin, cuts map[string][]model.Cutoff) {
	var all []model.Cutoff
	for _, folder := range one.folders {
		all = append(all, cuts[folder]...)
	}
	_, one.release.Doubted = checks.Faked(all)
}

func songOf(song model.SongFile, sound int) checks.Song {
	out := checks.Song{Sound: sound, Codec: song.Codec, Bitrate: song.Bitrate, Rate: song.SampleRate, Depth: song.BitDepth}
	switch {
	case song.Problem != "":
		out.Sound, out.Unheard = 0, checks.BarUnread
	case !song.Printed:
		out.Sound, out.Unheard = 0, checks.BarNoPrint
	}
	return out
}

// barred is why an album takes no part, whatever the other is like.
func (s *Service) barred(parts checks.Parts, one twin, discs checks.Discs) (checks.Bar, error) {
	if s.linked(one.span.goes) {
		return checks.BarLink, nil
	}
	if one.span.shut {
		return checks.BarShut, nil
	}
	entries := one.entries
	for _, entry := range entries {
		bootleg := func(t model.TrackRow) bool {
			return slices.ContainsFunc(t.Tags[model.TagReleaseStatus], func(v string) bool { return strings.EqualFold(v, statusBootleg) })
		}
		if slices.ContainsFunc(entry.Tracks, bootleg) {
			return checks.BarBootleg, nil
		}
	}
	if len(entries) > 1 && (checks.Whole(entries) == checks.DoubtUnclear || parts.Unclear(entries)) {
		return checks.BarParts, nil
	}
	for _, folder := range parts.Folders {
		if discs.May(folder) {
			return checks.BarShut, nil
		}
		below, err := s.albums.Below(folder)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(below, func(inner string) bool { return !slices.Contains(parts.Folders, inner) }) {
			return checks.BarNested, nil
		}
	}
	return checks.NoBar, nil
}

// sideOf is an album as the page shows it, with a stamp of its files; no stamp
// if they are not as the catalogue has them.
func (s *Service) sideOf(ctx context.Context, one twin) (Side, error) {
	first := one.albums[0]
	out := Side{Folders: one.folders, Title: first.HistoryName(), Artist: first.Artist, Year: first.Year, Tracks: len(one.songs),
		Compilation: one.release.Compilation, Doubted: one.release.Doubted, Goes: one.span.goes, Beside: one.span.beside,
		Frayed: slices.ContainsFunc(one.release.Songs, func(s checks.Song) bool { return s.Frayed })}
	for _, album := range one.albums {
		out.Cover = out.Cover || album.Cover != model.CoverNone
	}

	bitrates := 0
	for _, song := range one.songs {
		if !slices.Contains(out.Codecs, song.Codec) {
			out.Codecs = append(out.Codecs, song.Codec)
		}
		bitrates, out.Length = bitrates+song.Bitrate, out.Length+song.Length
		out.SampleRate, out.BitDepth = lowest(out.SampleRate, song.SampleRate), lowest(out.BitDepth, song.BitDepth)
	}
	out.Bitrate = bitrates / len(one.songs)

	files, asRead, err := s.filesOf(ctx, one.span.goes, one.songs)
	if err != nil || !asRead {
		return out, err
	}
	out.Others, out.OtherNames, out.stamp = len(files.others), files.others, files.stamp
	return out, nil
}

// lowest is the lower of two values, where 0 says nothing.
func lowest(a, b int) int {
	if a == 0 || b == 0 {
		return max(a, b)
	}
	return min(a, b)
}

// filesNow is what is in the folders of an album now.
type filesNow struct {
	stamp  string   // of name, size and time of every file
	others []string // files that are no audio
}

// filesOf reads the folders. asRead says that the audio files are those of songs,
// unchanged; without songs none is compared.
func (s *Service) filesOf(ctx context.Context, folders []string, songs []model.SongFile) (out filesNow, asRead bool, err error) {
	known := map[string]model.SongFile{}
	for _, song := range songs {
		known[path.Join(song.Folder, song.Name)] = song
	}

	hash := sha256.New()
	audio := 0
	for _, folder := range folders {
		names, err := scan.Names(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
		if err != nil {
			return out, false, nil // gone or shut: not as read
		}
		slices.Sort(names)
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return out, false, err
			}
			rel := path.Join(folder, name)
			file, err := scan.Stat(s.folders, model.Place{Root: model.RootLibrary, Rel: rel})
			if err != nil {
				return out, false, nil
			}
			_ = json.NewEncoder(hash).Encode([]any{rel, file.Size, file.Changed.UnixNano()})
			if song, ok := known[rel]; ok && (song.Size != file.Size || song.Changed.UnixNano() != file.Changed.UnixNano()) {
				return out, false, nil
			} else if ok {
				audio++
			} else {
				out.others = append(out.others, inSide(folders, folder, name))
			}
		}
		if songs != nil && !s.noNewAudio(folder, names, known) {
			return out, false, nil
		}
	}
	out.stamp = hex.EncodeToString(hash.Sum(nil))
	return out, songs == nil || audio == len(songs), nil
}

// inSide is how a file of one of the folders of an album is named: with that
// folder, where there are several.
func inSide(folders []string, folder, name string) string {
	if len(folders) == 1 {
		return name
	}
	return path.Join(path.Base(folder), name)
}

// noNewAudio says whether every audio file of a folder and of those below it is
// one the catalogue knows.
func (s *Service) noNewAudio(folder string, names []string, known map[string]model.SongFile) bool {
	dirs := map[string]bool{}
	for _, name := range names {
		dirs[path.Join(folder, path.Dir(name))] = true
	}
	for dir := range dirs {
		found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: dir})
		if err != nil {
			return false
		}
		if slices.ContainsFunc(found.Tracks, func(t model.Track) bool { _, ok := known[t.Place.Rel]; return !ok }) {
			return false
		}
	}
	return true
}

// ratingTag is in the name of every tag that holds a rating.
const ratingTag = "RATING"

// setAlone says what of each side the other lacks; nothing of it is carried
// over.
func (s *Service) setAlone(a, b *Side, one, two twin) error {
	kept := func(folders []string) (out []string, err error) {
		for _, folder := range folders {
			tags, err := s.albums.Kept(folder)
			if err != nil {
				return nil, err
			}
			out = append(out, tags...)
		}
		slices.Sort(out)
		return slices.Compact(out), nil
	}
	of, err := kept(one.folders)
	if err != nil {
		return err
	}
	other, err := kept(two.folders)
	if err != nil {
		return err
	}

	lacks := func(tags, in []string) []string {
		return slices.DeleteFunc(slices.Clone(tags), func(tag string) bool { return slices.Contains(in, tag) })
	}
	a.Kept, b.Kept = lacks(of, other), lacks(other, of)
	rated, err := s.ratedSongs(one, two)
	if err != nil {
		return err
	}
	hasRating := func(song model.SongFile) bool { return rated[path.Join(song.Folder, song.Name)] }
	a.Lyrics, b.Lyrics = only(one, two, hasWords), only(two, one, hasWords)
	a.Rated, b.Rated = only(one, two, hasRating), only(two, one, hasRating)
	a.Cover, b.Cover = a.Cover && !b.Cover, b.Cover && !a.Cover
	return nil
}

// only counts the songs of one that have something no song of the same recording
// in two has.
func only(one, two twin, has func(model.SongFile) bool) (n int) {
	there := map[int]bool{} // the recordings two has it for
	for i, song := range two.songs {
		if has(song) {
			there[two.release.Songs[i].Sound] = true
		}
	}
	for i, song := range one.songs {
		sound := one.release.Songs[i].Sound
		if has(song) && (sound == 0 || !there[sound]) {
			n++
		}
	}
	return n
}

func hasWords(song model.SongFile) bool { return song.Lyrics != model.LyricsNone }

// ratedSongs are the files of the albums with a rating, by folder and name: as
// a tag, or as players keep it in an MP3 file.
func (s *Service) ratedSongs(albums ...twin) (map[string]bool, error) {
	out := map[string]bool{}
	for _, of := range albums {
		for _, entry := range of.entries {
			for _, track := range entry.Tracks {
				if slices.ContainsFunc(slices.Collect(maps.Keys(track.Tags)), func(name string) bool { return strings.Contains(name, ratingTag) }) {
					out[path.Join(entry.Album.Folder, track.Name)] = true
				}
			}
		}
		for _, song := range of.songs {
			name := path.Join(song.Folder, song.Name)
			if s.rated == nil || out[name] {
				continue
			}
			abs, err := s.folders.Abs(model.Place{Root: model.RootLibrary, Rel: name})
			if err != nil {
				return nil, err
			}
			// One broken tag must not end the search for all albums.
			if out[name], err = s.rated(abs); err != nil {
				slog.Warn("look for a rating", "file", name, "err", err)
			}
		}
	}
	return out, nil
}
