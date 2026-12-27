package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Albums that are there twice (Z-06), found over the fingerprints as they are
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
}

// Ahead says whether the rule proposes which goes, or leaves it to the owner.
func (p Pair) Ahead() bool { return p.Why != checks.ByOwner }

// Side is an album of a pair; its folders may be several discs.
type Side struct {
	Folders              []string
	Title, Artist        string
	Year, Tracks         int
	Codecs               []string
	Bitrate              int // mean, kbit/s
	SampleRate, BitDepth int // the lowest of its tracks
	Length               time.Duration
	Compilation          bool
	Others               int // files that are no audio, which go with it
	Cover                bool
	Lyrics, Rated        int      // of what only it has: tracks
	Kept                 []string // and protected fields
	stamp                string
}

// Unsure is an album that looks to be there twice, and why none is proposed.
type Unsure struct {
	Folder, Other string
	Why           checks.Bar
}

// twin is an album as it is read for the search.
type twin struct {
	release checks.Release
	entries []model.Entry
	songs   []model.SongFile
	albums  []model.Album
	folders []string
}

const statusBootleg = "bootleg"

// AskTwice queues looking for albums that are there twice.
func (s *Service) AskTwice() error {
	return s.ask(ForTwice, s.planTwice)
}

// planTwice reads the catalogue and the files of the albums that look alike.
func (s *Service) planTwice(ctx context.Context) (Many, error) {
	if err := s.identify(); err != nil {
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
		out.Pairs = append(out.Pairs, Pair{Gone: gone, Stays: stays, Why: spare.Why, Either: spare.Either})
	}
	return out, nil
}

func unsure(a, b twin, why checks.Bar) Unsure {
	return Unsure{Folder: a.folders[0], Other: b.folders[0], Why: why}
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
	discs := checks.DiscsOf(shut)
	out := make([]twin, 0, len(parts))
	for _, album := range parts {
		one, err := s.twinOf(album, byFolder, tracks, sounds, discs)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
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
func (s *Service) twinOf(parts checks.Parts, songs map[string][]model.SongFile, tracks map[string][]model.TrackRow, sounds map[[2]string]int, discs checks.Discs) (twin, error) {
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
	out.release.Barred, err = s.barred(parts, out.entries, discs)
	return out, err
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
func (s *Service) barred(parts checks.Parts, entries []model.Entry, discs checks.Discs) (checks.Bar, error) {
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
	out := Side{Folders: one.folders, Title: titleOf(first), Artist: first.Artist, Year: first.Year, Tracks: len(one.songs),
		Compilation: one.release.Compilation}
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

	files, asRead, err := s.filesOf(ctx, one.folders, one.songs)
	if err != nil || !asRead {
		return out, err
	}
	out.Others, out.stamp = files.others, files.stamp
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
	stamp  string // of name, size and time of every file
	others int    // files that are no audio
}

// filesOf reads the folders. asRead says that the audio files are those of songs,
// unchanged; without songs none is compared.
func (s *Service) filesOf(ctx context.Context, folders []string, songs []model.SongFile) (out filesNow, asRead bool, err error) {
	known := map[string]model.SongFile{}
	for _, song := range songs {
		known[path.Join(song.Folder, song.Name)] = song
	}

	hash := sha256.New()
	audio, total := 0, 0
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
			total++
			_ = json.NewEncoder(hash).Encode([]any{rel, file.Size, file.Changed.UnixNano()})
			if song, ok := known[rel]; ok && (song.Size != file.Size || song.Changed.UnixNano() != file.Changed.UnixNano()) {
				return out, false, nil
			} else if ok {
				audio++
			}
		}
		if songs != nil && !s.noNewAudio(folder, names, known) {
			return out, false, nil
		}
	}
	out.stamp, out.others = hex.EncodeToString(hash.Sum(nil)), total-audio
	return out, songs == nil || audio == len(songs), nil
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
	a.Lyrics, b.Lyrics = only(one, two, hasWords), only(two, one, hasWords)
	a.Rated, b.Rated = only(one, two, hasRating), only(two, one, hasRating)
	a.Cover, b.Cover = a.Cover && !b.Cover, b.Cover && !a.Cover
	return nil
}

// only counts the songs of one that have something no song of the same recording
// in two has.
func only(one, two twin, has func(model.SongFile, twin) bool) (n int) {
	there := map[int]bool{} // the recordings two has it for
	for i, song := range two.songs {
		if has(song, two) {
			there[two.release.Songs[i].Sound] = true
		}
	}
	for i, song := range one.songs {
		sound := one.release.Songs[i].Sound
		if has(song, one) && (sound == 0 || !there[sound]) {
			n++
		}
	}
	return n
}

func hasWords(song model.SongFile, _ twin) bool { return song.Lyrics != model.LyricsNone }

func hasRating(song model.SongFile, of twin) bool {
	for _, entry := range of.entries {
		for _, track := range entry.Tracks {
			if entry.Album.Folder == song.Folder && track.Name == song.Name {
				return slices.ContainsFunc(slices.Collect(maps.Keys(track.Tags)), func(name string) bool { return strings.Contains(name, ratingTag) })
			}
		}
	}
	return false
}
