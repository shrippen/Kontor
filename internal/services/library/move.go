package library

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
)

// Moving albums by the path rules (S-03). One album is its folder with all in
// it; of one on several discs, the folder above its disc folders:
//
//	Ann/Fog/{CD1/1.flac, CD2/1.flac, Scans/x.jpg}
//	  ─► Ann/[2001] Fog/{CD1/01 - One.flac, CD2/01 - Two.flac, Scans/x.jpg}
//
// Tracks get the names of the rules, lyrics that of their track, all else
// keeps its own. No file stays behind; empty folders do, and are named.

const (
	// longestName and longestPath are what Linux takes, in bytes.
	longestName = 255
	longestPath = 4095
	// artistStem names the picture of an artist in his folder: "artist.jpg".
	artistStem = "artist"
)

// Why an album is left out of a move; see SkipWhy.
const (
	skipTaken    SkipWhy = "taken"    // the new folder holds files
	skipShared   SkipWhy = "shared"   // two albums want one folder
	skipNames    SkipWhy = "names"    // two files would share a name, but for case or form
	skipSpelling SkipWhy = "spelling" // a folder is there in another spelling
	skipLong     SkipWhy = "long"     // the path is too long
	skipTags     SkipWhy = "tags"     // the tags give no path
	skipUnread   SkipWhy = "unread"   // a track cannot be read
	skipStale    SkipWhy = "stale"    // the files are not as last read
	skipNested   SkipWhy = "nested"   // another album lies in its folder
	skipRoot     SkipWhy = "root"     // its files lie right in the library
	skipInside   SkipWhy = "inside"   // the new folder lies in the old one
	skipSplit    SkipWhy = "split"    // the rules put its tracks into several folders
	skipFiles    SkipWhy = "files"    // a file cannot be moved, see Err
	skipDivided  SkipWhy = "divided"  // a file has no one disc folder to go to
	skipMerged   SkipWhy = "merged"   // two folders of the album would become one
	// skipOneFolder means the disk takes the old and new name for one folder.
	skipOneFolder SkipWhy = "onefolder"
)

// leftOut says why an album cannot be moved as the rules want.
type leftOut struct {
	why   SkipWhy
	other string // the folder or file in the way
	err   error
}

func (l *leftOut) Error() string { return string(l.why) + " " + l.other }

// errInPlace means the album lies and is named as the rules want.
var errInPlace = errors.New("it is where the rules want it")

// MovedKind tells the files of a move apart.
type MovedKind int

const (
	MovedTrack MovedKind = iota
	MovedLyrics
	MovedOther
)

// Moved is a file that moves, by its names below the old and the new folder.
type Moved struct {
	From, To string
	Kind     MovedKind
	size     int64
	changed  time.Time
}

// AlbumMove is what moving one album does.
type AlbumMove struct {
	Folder, To    string // the same when only names change
	Title         string
	Files         []Moved
	Tracks, Words int      // of Files
	Others        int      // of Files
	Picture       []string // pictures of the artist that come along, by name
	Stays         []string // those that stay where they are
	Empty         []string // folders without a file, which stay
	stamp         string
	folders       []string   // of the catalogue, below Folder
	tags          model.Tags // of the first track
	ext           string     // of the first track
}

// mover works out moves against the catalogue as it is now.
type mover struct {
	s       *Service
	folders []string // of all albums, sorted
	among   *paths.Catalogue
}

func (s *Service) newMover() (*mover, error) {
	folders, err := s.albums.Folders()
	if err != nil {
		return nil, err
	}
	slices.Sort(folders)
	m := &mover{s: s, folders: folders, among: paths.NewCatalogue()}

	// The discs of one album are one for %aunique too.
	firsts, _, err := s.firstTracks()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, f := range firsts {
		if root := m.rootOf(f.folder); !seen[root] {
			seen[root] = true
			m.among.Add(root, f.tags)
		}
	}
	return m, nil
}

// below returns the albums in a folder and in those below it.
func (m *mover) below(folder string) []string {
	var out []string
	if _, there := slices.BinarySearch(m.folders, folder); there {
		out = append(out, folder)
	}
	first, _ := slices.BinarySearch(m.folders, folder+"/")
	for _, f := range m.folders[first:] {
		if !strings.HasPrefix(f, folder+"/") {
			break
		}
		out = append(out, f)
	}
	return out
}

// rootOf is the folder of the whole album: the one above a disc, if all albums
// below that one are discs.
func (m *mover) rootOf(folder string) string {
	up := path.Dir(folder)
	if up == "." || !checks.IsDisc(path.Base(folder)) {
		return folder
	}
	for _, f := range m.below(up) {
		if f != up && (path.Dir(f) != up || !checks.IsDisc(path.Base(f))) {
			return folder
		}
	}
	return up
}

// heard is a track of an album, by its name below the album's folder, where
// the rules want it, and its disc.
type heard struct {
	rel, want string
	disc      int // 0 if the tags name none
}

// moveOf works out what moving the album at root does; *leftOut says why it
// cannot, errInPlace that there is nothing to do.
func (m *mover) moveOf(ctx context.Context, root string) (AlbumMove, error) {
	out := AlbumMove{Folder: root, folders: m.below(root)}
	if root == "." {
		return out, &leftOut{why: skipRoot}
	}

	// An album of its own below keeps the folder where it is; discs are a part.
	for _, f := range out.folders {
		if f != root && (path.Dir(f) != root || !checks.IsDisc(path.Base(f))) {
			return out, &leftOut{why: skipNested, other: f}
		}
	}

	entries, tracks, err := m.read(&out)
	if err != nil {
		return out, err
	}
	if out.To, err = targetOf(tracks); err != nil {
		return out, err
	}
	if model.SameFolder(out.To, root) {
		out.To = root
	}
	names := namesUnder(out, tracks)
	if out.To == root && !slices.ContainsFunc(tracks, func(t heard) bool { return names[t.rel] != t.rel }) {
		return out, errInPlace
	}
	if out.To != root && strings.HasPrefix(out.To, root+"/") {
		return out, &leftOut{why: skipInside}
	}
	if err := m.list(ctx, &out, entries, tracks, names); err != nil {
		return out, err
	}
	if err := m.fits(out); err != nil {
		return out, err
	}
	out.stamp = stampOfMove(out)
	return out, nil
}

// read takes the album from the catalogue and asks the rules for each track.
func (m *mover) read(out *AlbumMove) ([]model.Entry, []heard, error) {
	var entries []model.Entry
	var tracks []heard
	for _, folder := range out.folders {
		entry, err := m.s.albums.Entry(folder)
		if errors.Is(err, repos.ErrNoAlbum) {
			return nil, nil, &leftOut{why: skipStale}
		}
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, entry)
		out.Title = cmp.Or(out.Title, titleOf(entry.Album))

		for _, track := range entry.Tracks {
			if track.Problem != "" {
				return nil, nil, &leftOut{why: skipUnread, other: track.Name}
			}
			want, err := m.s.rules.TrackAmong(track.Tags, path.Ext(track.Name), m.among, out.Folder)
			if errors.Is(err, paths.ErrTags) {
				return nil, nil, &leftOut{why: skipTags}
			}
			if err != nil {
				return nil, nil, err
			}
			if out.tags == nil {
				out.tags, out.ext = track.Tags, path.Ext(track.Name)
			}
			rel := path.Join(subfolder(out.Folder, folder), track.Name)
			tracks = append(tracks, heard{rel: rel, want: want, disc: checks.DiscOf(track.Tags)})
		}
	}
	if len(tracks) == 0 {
		return nil, nil, &leftOut{why: skipStale}
	}
	return entries, tracks, nil
}

// subfolder is the folder of f below root, "." for root itself.
func subfolder(root, f string) string {
	if f == root {
		return "."
	}
	return strings.TrimPrefix(f, root+"/")
}

// targetOf is the one folder the rules want all tracks in; a disc folder of
// the rules is part of it.
func targetOf(tracks []heard) (string, error) {
	out := ""
	for _, t := range tracks {
		dir := path.Dir(t.want)
		if checks.IsDisc(path.Base(dir)) {
			dir = path.Dir(dir)
		}
		if out != "" && dir != out {
			return "", &leftOut{why: skipSplit}
		}
		out = dir
	}
	return out, nil
}

// namesUnder are the names of the tracks below the new folder. A disc folder
// of the album stays, unless the rules name their own.
func namesUnder(move AlbumMove, tracks []heard) map[string]string {
	out := map[string]string{}
	for _, t := range tracks {
		name, ruled := strings.CutPrefix(t.want, move.To+"/")
		if !ruled || !strings.Contains(name, "/") {
			name = path.Join(path.Dir(t.rel), path.Base(t.want))
		}
		out[t.rel] = name
	}
	return out
}

// list looks at the folder: it must hold what the catalogue says, and every
// file in it gets its new name.
func (m *mover) list(ctx context.Context, out *AlbumMove, entries []model.Entry, tracks []heard, names map[string]string) error {
	found, err := m.onDisk(ctx, out.Folder)
	if err != nil {
		return err
	}
	if err := unchangedSince(*out, entries, found); err != nil {
		return err
	}

	stems := stemsOf(names)
	shifts, parts, err := discDirs(*out, tracks, names, found)
	if err != nil {
		return err
	}
	dests := make([]string, 0, len(found))
	for _, file := range found {
		one := Moved{From: file.Name, To: file.Name, Kind: MovedOther, size: file.Size, changed: file.Changed}
		to, track := names[file.Name]
		stem, ofTrack := stems[stemOf(file.Name)]
		switch {
		case track:
			one.To, one.Kind = to, MovedTrack
		case checks.IsLyric(file.Name) && ofTrack:
			one.To, one.Kind = stem+path.Ext(file.Name), MovedLyrics
		default:
			if in := out.folderOf(file.Name); parts.folders[in] {
				one.To = parts.of(in, file.Name)
			} else {
				one.To = shifts.of(in, file.Name)
			}
			if checks.IsLyric(file.Name) {
				one.Kind = MovedLyrics
			}
		}
		dests = append(dests, one.To)
		if out.To != out.Folder || one.From != one.To {
			out.add(one)
		}
	}
	if err := namesApart(*out, found); err != nil {
		return err
	}
	if len(parts.folders) > 0 {
		if err := m.apartFrom(*out, found, dests, names); err != nil {
			return err
		}
	}
	out.Empty, err = m.empty(*out)
	return err
}

// apartFrom is apart for a move that parts a folder: with the disc folders it
// makes, and those that stand while it runs.
func (m *mover) apartFrom(move AlbumMove, found []model.File, dests []string, names map[string]string) error {
	var made []string
	for rel, to := range names {
		if dir := path.Dir(to); dir != "." && (move.To != move.Folder || dir != path.Dir(rel)) {
			made = append(made, dir)
		}
	}
	slices.Sort(made)

	// What cannot be looked at, or is not there, is for fits to tell.
	empty, _ := scan.Bare(m.s.folders, model.Place{Root: model.RootLibrary, Rel: move.To})
	if err := apart(slices.Compact(made), dests, empty); err != nil {
		return err
	}
	if move.To != move.Folder {
		return nil
	}
	return ontoFolder(found, dests, empty)
}

// stemsOf maps the stem of each track to its new one: "01 x.lrc" goes with
// "01 x.flac". Of two tracks with one stem the first by name counts.
func stemsOf(names map[string]string) map[string]string {
	out := map[string]string{}
	for _, rel := range slices.Sorted(maps.Keys(names)) {
		if _, taken := out[stemOf(rel)]; !taken {
			out[stemOf(rel)] = strings.TrimSuffix(names[rel], path.Ext(names[rel]))
		}
	}
	return out
}

// empty are the folders without a file that stay: all of a folder that is
// left, else those in a folder that files leave.
func (m *mover) empty(move AlbumMove) ([]string, error) {
	found, err := scan.Bare(m.s.folders, model.Place{Root: model.RootLibrary, Rel: move.Folder})
	if err != nil {
		return nil, &leftOut{why: skipFiles, err: err}
	}
	return slices.DeleteFunc(found, func(folder string) bool {
		return move.To == move.Folder && !slices.ContainsFunc(move.Files, func(f Moved) bool {
			return path.Dir(f.From) != path.Dir(f.To) && strings.HasPrefix(folder, path.Dir(f.From)+"/")
		})
	}), nil
}

func stemOf(name string) string { return model.AnyCaseForm(strings.TrimSuffix(name, path.Ext(name))) }

func (a *AlbumMove) add(file Moved) {
	a.Files = append(a.Files, file)
	switch file.Kind {
	case MovedTrack:
		a.Tracks++
	case MovedLyrics:
		a.Words++
	default:
		a.Others++
	}
}

// onDisk names every file below the folder; a link, a half written file or
// one that cannot be read leaves the album where it is.
func (m *mover) onDisk(ctx context.Context, folder string) ([]model.File, error) {
	place := model.Place{Root: model.RootLibrary, Rel: folder}
	found, hidden, err := scan.Tree(ctx, m.s.folders, place)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &leftOut{why: skipStale}
	}
	if err != nil {
		return nil, &leftOut{why: skipFiles, err: err}
	}
	for _, name := range hidden {
		found = append(found, model.File{Name: name})
	}

	every, err := scan.Every(m.s.folders, place)
	if err != nil {
		return nil, &leftOut{why: skipFiles, err: err}
	}
	for _, name := range every {
		if strings.HasPrefix(path.Base(name), model.OwnPrefix) {
			return nil, &leftOut{why: skipFiles, other: name}
		}
	}
	slices.SortFunc(found, func(a, b model.File) int { return strings.Compare(a.Name, b.Name) })
	return found, nil
}

// unchangedSince makes sure the files are those the catalogue was read from,
// whose tags name the new paths.
func unchangedSince(move AlbumMove, entries []model.Entry, found []model.File) error {
	disk := map[string]model.File{}
	for _, file := range found {
		disk[file.Name] = file
	}
	known := map[string]bool{}
	for i, entry := range entries {
		sub := subfolder(move.Folder, move.folders[i])
		files := slices.Clone(entry.Others)
		for _, t := range entry.Tracks {
			files = append(files, model.File{Name: t.Name, Size: t.Size, Changed: t.Changed})
		}
		for _, file := range files {
			rel := path.Join(sub, file.Name)
			now, there := disk[rel]
			if !there || now.Size != file.Size || !now.Changed.Equal(file.Changed) {
				return &leftOut{why: skipStale, other: rel}
			}
			known[rel] = true
		}
	}
	for _, file := range found {
		if scan.Music(file.Name) && !known[file.Name] && !strings.HasPrefix(path.Base(file.Name), ".") {
			return &leftOut{why: skipStale, other: file.Name}
		}
	}
	return nil
}

// fits makes sure the new names can lie there: none too long, and nobody
// else's files in the folder.
func (m *mover) fits(move AlbumMove) error {
	for _, file := range move.Files {
		rel := path.Join(move.To, file.To)
		abs, err := m.s.folders.Abs(model.Place{Root: model.RootLibrary, Rel: rel})
		if err != nil {
			return err
		}
		long := func(name string) bool { return len(name) > longestName }
		if len(abs) > longestPath || slices.ContainsFunc(strings.Split(rel, "/"), long) {
			return &leftOut{why: skipLong, other: rel}
		}
	}
	if move.To == move.Folder {
		return nil
	}
	return m.vacant(move)
}

// namesApart refuses a new name that another file of the move wants too, or
// that a file there has, but for case or Unicode form.
func namesApart(move AlbumMove, found []model.File) error {
	held := map[string]string{} // form → the file that is there
	for _, file := range found {
		rel := path.Join(move.Folder, file.Name)
		held[model.AnyCaseForm(rel)] = rel
	}
	wanted := map[string]bool{}
	for _, file := range move.Files {
		key := model.AnyCaseForm(path.Join(move.To, file.To))
		by, there := held[key]
		if wanted[key] || there && by != path.Join(move.Folder, file.From) {
			return &leftOut{why: skipNames, other: file.To}
		}
		wanted[key] = true
	}
	return nil
}

// vacant makes sure the new folder holds no file but those of the album.
func (m *mover) vacant(move AlbumMove) error {
	place := model.Place{Root: model.RootLibrary, Rel: move.To}
	way, err := scan.Obstacle(m.s.folders, place)
	if err != nil || way != "" {
		return &leftOut{why: skipTaken, other: way, err: err}
	}
	// A disk that ignores case takes "ann" and "Ann" for one folder.
	old := model.Place{Root: model.RootLibrary, Rel: move.Folder}
	if one, err := scan.Within(m.s.folders, old, place); err != nil || one {
		return &leftOut{why: skipOneFolder, err: err}
	}
	names, err := scan.Every(m.s.folders, place)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &leftOut{why: skipTaken, other: move.To, err: err}
	}
	for _, name := range names {
		if rel := path.Join(move.To, name); !strings.HasPrefix(rel, move.Folder+"/") {
			return &leftOut{why: skipTaken, other: move.To}
		}
	}
	return nil
}

// stampOfMove tells whether a move is still what was shown.
func stampOfMove(move AlbumMove) string {
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	_ = enc.Encode([]any{move.Folder, move.To})
	for _, f := range move.Files {
		_ = enc.Encode([]any{f.From, f.To, f.size, f.changed.UnixNano()})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// artistOf says whether the rules give the artist of these tags a folder of
// his own above the album's: another artist, another folder there.
func (m *mover) artistOf(move AlbumMove) (bool, error) {
	other := maps.Clone(move.tags)
	other[model.TagAlbumArtist], other[model.TagArtist] = []string{"kontor probe"}, []string{"kontor probe"}

	own, err := m.s.rules.TrackAmong(move.tags, move.ext, m.among, move.Folder)
	if err != nil {
		return false, err
	}
	probe, err := m.s.rules.TrackAmong(other, move.ext, m.among, move.Folder)
	if errors.Is(err, paths.ErrTags) {
		return false, nil
	}
	return err == nil && path.Dir(path.Dir(own)) != path.Dir(path.Dir(probe)), err
}

// pictures are the pictures of the artist in a folder.
func (m *mover) pictures(folder string) ([]string, error) {
	_, files, _, err := scan.Level(m.s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, f := range files {
		ext := path.Ext(f.Name)
		if model.PictureExts[strings.ToLower(ext)] && strings.EqualFold(strings.TrimSuffix(f.Name, ext), artistStem) {
			out = append(out, f.Name)
		}
	}
	return out, err
}

// takesPictures says whether the pictures of the artist can go to the folder
// above the new one: it is his, and has none.
func (m *mover) takesPictures(move AlbumMove) (bool, error) {
	from, to := path.Dir(move.Folder), path.Dir(move.To)
	if from == "." || to == "." || from == to {
		return false, nil
	}
	own, err := m.artistOf(move)
	if err != nil || !own {
		return false, err
	}
	there, err := m.pictures(to)
	return len(there) == 0, err
}
