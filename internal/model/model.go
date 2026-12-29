// Package model holds the types and names every block may use. No logic
// beyond small helpers, no I/O.
package model

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// Root is one of the folders Kontor works in. A Place names a file by root
// and relative path, so a stored change survives a moved mount point.
type Root string

const (
	RootInbox   Root = "inbox"
	RootLibrary Root = "library"
	RootTrash   Root = "trash"
	// RootStaging is where plugins load into. It is no music folder: no
	// setting names it, only the check of what a plugin fetched reads it.
	RootStaging Root = "staging"
	// RootWork is where the m4b joined from the files of a book waits for its
	// change: a folder of Kontor's own data, only for libraries of audiobooks.
	// A change copies from there and alters nothing in it; it need not be
	// there.
	RootWork Root = "work"
	// RootBackup holds the originals of audiobooks that were made into m4b
	// elsewhere, only for libraries of audiobooks and if "backup" names it. A
	// change moves a file from there to the trash and back, nothing else.
	RootBackup Root = "backup"
	// RootArtists holds the pictures of artists for Navidrome's ArtistImageFolder
	// (C-02), only if "artist_images" names it. Only pictures lie there, directly
	// in the folder.
	RootArtists Root = "artists"
)

// LaneAuto is the inbox folder that imports by itself.
const LaneAuto = "auto"

// LanePreview is the inbox folder that only shows: nothing in it is taken in by itself.
const LanePreview = "preview"

// Place is a file or folder below a root, e.g. library + "Artist/[2018] Album".
type Place struct {
	Root Root
	Rel  string
}

func (p Place) String() string { return string(p.Root) + ":" + p.Rel }

// Tags maps a tag name to its values. In a wish, an empty list means
// "remove this tag"; a name that is absent stays as it is.
type Tags map[string][]string

// Tag names more than one block needs (testkit counts), spelled as wrkit
// normalizes them. A name only one block uses stays there, as text.
const (
	TagAlbum             = "ALBUM"
	TagAlbumArtist       = "ALBUMARTIST"
	TagAlbumArtistCredit = "ALBUMARTIST_CREDIT"
	TagAlbumArtists      = "ALBUMARTISTS"
	TagAlbumArtistID     = "MUSICBRAINZ_ALBUMARTISTID"
	TagAlbumComment      = "MUSICBRAINZ_ALBUMCOMMENT"
	TagArtist            = "ARTIST"
	TagArtists           = "ARTISTS"
	TagArtistID          = "MUSICBRAINZ_ARTISTID"
	TagASIN              = "ASIN"
	TagBarcode           = "BARCODE"
	TagCatalogNumber     = "CATALOGNUMBER"
	TagComposer          = "COMPOSER" // of a book: who reads it
	TagDate              = "DATE"
	TagDisc              = "DISCNUMBER"
	TagDiscSubtitle      = "DISCSUBTITLE"
	TagDiscTotal         = "DISCTOTAL"
	TagGenre             = "GENRE"
	TagLabel             = "LABEL"
	TagSubtitle          = "SUBTITLE"
	TagPublisher         = "PUBLISHER"
	TagLanguage          = "LANGUAGE"
	TagLyrics            = "LYRICS"
	TagMedia             = "MEDIA"
	TagOriginalDate      = "ORIGINALDATE"
	TagReleaseCountry    = "RELEASECOUNTRY"
	TagReleaseGroupID    = "MUSICBRAINZ_RELEASEGROUPID"
	TagReleaseID         = "MUSICBRAINZ_ALBUMID"
	TagRecordingID       = "MUSICBRAINZ_TRACKID" // the recording, as MusicBrainz names it
	TagReleaseStatus     = "RELEASESTATUS"
	TagReleaseType       = "RELEASETYPE"
	TagSeries            = "SERIES"
	TagSeriesPart        = "SERIES-PART"
	TagTitle             = "TITLE"
	TagTrack             = "TRACKNUMBER"
	TagTrackTotal        = "TRACKTOTAL"

	// What the sound tells (E-17).
	TagTempo = "BPM"
	TagKey   = "INITIALKEY"

	// Loudness (E-17): ReplayGain, for Opus the gains of R128.
	TagTrackGain     = "REPLAYGAIN_TRACK_GAIN"
	TagTrackPeak     = "REPLAYGAIN_TRACK_PEAK"
	TagAlbumGain     = "REPLAYGAIN_ALBUM_GAIN"
	TagAlbumPeak     = "REPLAYGAIN_ALBUM_PEAK"
	TagTrackGainR128 = "R128_TRACK_GAIN"
	TagAlbumGainR128 = "R128_ALBUM_GAIN"
)

// CodecOpus is how TagLib names Opus: its loudness tags differ.
const CodecOpus = "opus"

// noLoudness are the formats that cannot take loudness tags: WMA does not
// hold them, the sound of the others cannot be checked after writing.
var noLoudness = []string{".wma", ".ape", ".wv", ".mpc"}

// TakesLoudness says whether the file of this name can take loudness tags.
func TakesLoudness(name string) bool {
	return !slices.Contains(noLoudness, strings.ToLower(path.Ext(name)))
}

// Print is the sound of the start of a file, to find it again (Z-06).
type Print struct {
	Folder, Name string
	Length       time.Duration // of the whole file
	Items        []uint32      // Chromaprint, one per 0.12 s or so
}

// SongFile is an audio file of the library as the search for albums that are
// there twice sees it (Z-06).
type SongFile struct {
	Folder, Name         string
	Codec                string
	Bitrate              int // kbit/s
	SampleRate, BitDepth int
	Length               time.Duration
	Lyrics               LyricsKind
	Problem              string // why it cannot be read, or ""
	Size                 int64
	Changed              time.Time
	Printed              bool // there is a fingerprint of it as it is
}

// DoubleList says which groups of doubles are meant.
type DoubleList int

const (
	ListedDoubles DoubleList = iota // those the page shows
	HiddenDoubles                   // those the owner does not want to see
)

// DoubleGroup is files that hold the same recording; Key stays while their
// sound does, also when they are moved or tagged anew.
type DoubleGroup struct {
	Key    string
	Tracks []DoubleTrack
	// Sampler: one of them is on a compilation, so the doubling is meant.
	Sampler bool
}

// DoubleTrack is one title of a group, as the catalogue has it.
type DoubleTrack struct {
	Folder, Name  string
	Artist, Title string
	Album         string
	AlbumArtist   string
	Type          string // of the album, as Album.Type
	Codec         string
	Bitrate       int // kbit/s
	Length        time.Duration
}

// Chapter is a named place in the sound of a book (G-04).
type Chapter struct {
	Start time.Duration
	Title string
}

// Track is an audio file as it lies on disk.
type Track struct {
	Place    Place
	Size     int64
	Changed  time.Time
	Length   time.Duration
	Audio    Audio
	Pictures int
	Tags     Tags
	Problem  string // why it cannot be read, or ""
	// Actual is what the file is by its content, if its extension says
	// another (#288); FormatUnknown otherwise.
	Actual FileFormat
	// Recordings are those its sound is known as, a hint for match (E-16);
	// nil: not asked.
	Recordings []string
}

// Readable says whether the file could be read.
func (t Track) Readable() bool { return t.Problem == "" }

// Audio is the technical side of a track.
type Audio struct {
	Codec      string // as TagLib names it, e.g. "flac", "mpeg"
	Bitrate    int    // kbit/s
	SampleRate int    // Hz
	BitDepth   int    // 0 for lossy formats
}

// File is any file in an album folder, by its name there.
type File struct {
	Name    string
	Size    int64
	Changed time.Time
	Touched time.Time // the last write of any kind, also one that kept Changed (cp -p)
}

// Branch is a folder of the library with what lies below it at any depth.
type Branch struct {
	Name    string
	Folder  string // the whole path
	Albums  int
	Foreign int  // files that do not belong to the music
	Empty   bool // no file at all
	Unread  bool // something hidden or unfinished, which the scan left out
}

// Bare is what the last scan found in a folder without music.
type Bare struct {
	Files  int
	Unread bool // it holds something the scan left out; albums are named too then
}

// AlbumFile is a file of an album folder in the catalogue.
type AlbumFile struct {
	Folder string
	File
}

// Folder is what a scan found: the audio files and the rest.
type Folder struct {
	Place  Place
	Tracks []Track
	Others []File
	Lyrics []LyricFile // of Others, those that may be lyrics
}

// Below is the name of a file of the folder, as seen from it: "CD1/01.mp3".
func (f Folder) Below(track Track) string {
	if f.Place.Rel == "." {
		return track.Place.Rel
	}
	return strings.TrimPrefix(track.Place.Rel, f.Place.Rel+"/")
}

// Reading says which albums or books a scan reads.
type Reading int

const (
	ReadChanged Reading = iota // only what is new, changed or unread
	ReadAll                    // every one, whatever the catalogue says (A-04)
)

// ArtistNames says which name an artist gets; settings.ArtistLanguage picks one
// by country.
type ArtistNames string

const (
	// NamesEnglish is NamesScript, and for a Latin name too the English one
	// MusicBrainz has as primary artist name: "Česká filharmonie" becomes
	// "Czech Philharmonic".
	NamesEnglish ArtistNames = "en"
	// NamesScript is the English name of an artist in another script only.
	NamesScript   ArtistNames = "script"
	NamesOriginal ArtistNames = "original" // the one MusicBrainz leads with, as beets
)

// ArtistChoice is what the rules say of one artist of a release.
type ArtistChoice struct {
	Name    string // as MusicBrainz leads
	Named   string // as it is to be written
	Country string // "": MusicBrainz names none
	Rule    ArtistNames
}

// Release is a proposal for the tags of an album, e.g. from MusicBrainz.
type Release struct {
	ID     string
	Tracks []ReleaseTrack
	Source []byte // the service's answer, for scoring; nil when none
}

// Query is what a search for a release knows of an inbox folder.
type Query struct {
	Artist, Album string
	Tracks        int // 0: unknown
}

// Candidate is a release a search found, with what tells it apart.
type Candidate struct {
	ReleaseID     string
	Title, Artist string
	OtherArtist   string // the name an import writes, if another: the library may have the album under either
	// MoreArtists are further names the library may have it under, one a
	// line; searches stored before lack them.
	MoreArtists   string
	Year          int
	Country       string
	Label         string
	CatalogNumber string
	Format        string // e.g. "CD" or "CD + DVD"
	Tracks        int
	Score         int     // MusicBrainz' own, 0 to 100
	Match         float64 // Kontor's, the folder's tags against the release, 0 to 100
	Missing       int     // tracks of the release the folder lacks (E-09); 0 when complete
	Unscored      string  // why there is no Match, e.g. "release has no audio tracks"; "" when scored
	Unlike        Unlike  // what of the tags lowers Match; empty in searches stored before
	ByFingerprint bool    // only the sound of the files led to it (E-16)
	// Untold means ByFingerprint while the tags name no album or no artist:
	// too little to import without asking, whatever Match says (E-05).
	Untold bool
	// Wide means only a search wider than the names in the tags found it: like
	// Untold too little to import without asking.
	Wide bool
	// BySource means the page the folder comes from names this release.
	BySource bool
	// Tied means another edition matches as well and is preferred as much,
	// but would be written otherwise: the owner chooses.
	Tied bool
	// Named means an equal one came after it because a file names this one.
	Named bool
	// Preferred means an equal one came after it by preference (E-07).
	Preferred bool
}

// Left says what took a folder of the inbox away.
type Left string

const (
	LeftStored  Left = "stored"  // an import took it into the library
	LeftTrashed Left = "trashed" // it was put in the trash
	LeftGone    Left = "gone"    // moved, removed outside Kontor, or not known
)

// Unlike names what a folder's tags say otherwise than a release.
type Unlike struct {
	Album, Artist, Label, Catalog, Barcode, Format bool
	Tracks                                         int // whose title differs
	TrackArtists                                   int // whose artist differs
	Lacking                                        int // without a title or an artist in the files
}

// Edition is what tells a release apart from the others of its group.
type Edition struct {
	ID             string
	Title          string
	Status         string // e.g. "Official"
	Country        string // e.g. "DE" or "XW"
	Date           string // "2001", "2001-05" or "2001-05-14"; "" unknown
	Barcode        string
	CatalogNumbers []string
	Formats        []string // of the discs that hold sound
	Tracks         int      // on those discs
}

// ErrKeyRefused means a service takes none of the keys it was given: asking
// again helps only with others.
var ErrKeyRefused = errors.New("the key is refused")

// ErrProRequired is ErrKeyRefused for a key whose account lacks the paid plan
// the call needs.
var ErrProRequired = fmt.Errorf("%w: Last.fm asks for a Pro account", ErrKeyRefused)

// Heard is what AcoustID knows of the sound of one file (E-16).
type Heard struct {
	Releases   []HeardRelease // each once
	Recordings []string       // the MusicBrainz IDs of the recordings it is, each once
}

// HeardRelease is a release the sound of a file is known from.
type HeardRelease struct {
	ID    string
	Score float64 // how alike the sounds are, 1 at most
}

// Found is what a search found for an inbox folder: up to five releases by
// name, five by its source, five by its sound and five more editions of the
// best one, best first, or the Problem that stopped it.
type Found struct {
	Folder     string
	Changed    time.Time // the last write to any of its files when it was searched
	Files      int       // how many files it held then
	Bytes      int64     // and their size
	Searched   time.Time
	Tries      int // searches by itself since the folder changed (W-01)
	Candidates []Candidate
	Problem    string    // e.g. "no audio files"; "" when searched
	Sound      Sound     // what the folder holds, as searched
	Existing   string    // the library folder its import ran into (E-10), or ""
	Albums     []Group   // the albums its files belong to (E-12); nil: not known (searched before they were kept)
	Damaged    []Damaged // its files that are not whole (E-13); nil: not known
	// Misnamed are its files whose extension does not fit their content;
	// nil: not looked at.
	Misnamed  []Misnamed
	Unheard   bool // its sound could have helped but was not asked about: no keys, or no answer (E-16)
	BeforeM4B bool // searched when an m4b did not count as music
	HasM4B    bool // of what a folder holds now; not stored
}

// Damage says what is wrong with the sound of a file (E-13).
type Damage string

const (
	Whole Damage = ""      // nothing found, or a format that cannot tell
	Cut   Damage = "cut"   // the end is missing, e.g. a broken download
	Holed Damage = "holed" // a part in the middle is missing or altered
	Alien Damage = "alien" // not the format its name says
	// Unread is a file that cannot be read at all: no permission, a broken
	// disk. It may be over later.
	Unread Damage = "unread"
)

// Misnamed is a file whose extension does not fit its content.
type Misnamed struct {
	File   string // below the folder
	Format FileFormat
}

// Damaged is a file whose sound is not whole.
type Damaged struct {
	File string // below its folder: "CD1/01.flac"
	What Damage
}

// Group is the part of a folder that belongs to one album (E-12).
type Group struct {
	Name   string
	Tracks int
	// Files are what it takes when the folder is split, Stays what no album
	// of the folder takes (kept in its first group only): "/" paths below
	// the folder, as JoinNames gives them; "" in a folder of one album.
	// Strings, so groups compare.
	Files string `json:",omitempty"`
	Stays string `json:",omitempty"`
}

// namesSep parts the names in one string: no file name holds it.
const namesSep = "\x00"

// JoinNames puts file names into one string.
func JoinNames(names []string) string { return strings.Join(names, namesSep) }

// SplitNames takes the names of JoinNames apart again.
func SplitNames(joined string) []string {
	if joined == "" {
		return nil
	}
	return strings.Split(joined, namesSep)
}

// Sound sums up the sound of an album to compare two copies of it (E-10).
type Sound struct {
	Tracks     int
	Expected   int    // tracks the album should have; 0: not known
	Codec      string // "mixed" if the tracks differ
	SampleRate int    // the highest of its tracks, in Hz
	BitDepth   int    // the highest; 0 for lossy formats
	Bitrate    int    // the mean in kbit/s
	Length     time.Duration
}

// CodecMixed stands for an album whose tracks differ in format.
const CodecMixed = "mixed"

// SoundOf sums up the tracks; expected is the number of tracks the album
// should have, 0 when unknown. Tracks that cannot be read count for their
// length only.
func SoundOf(tracks []Track, expected int) Sound {
	out := Sound{Tracks: len(tracks), Expected: expected}
	readable, bitrates := 0, 0
	for _, track := range tracks {
		out.Length += track.Length
		if track.Problem != "" {
			continue
		}
		out.SampleRate = max(out.SampleRate, track.Audio.SampleRate)
		out.BitDepth = max(out.BitDepth, track.Audio.BitDepth)
		readable++
		bitrates += track.Audio.Bitrate
		if out.Codec == "" {
			out.Codec = track.Audio.Codec
		}
		if out.Codec != track.Audio.Codec {
			out.Codec = CodecMixed
		}
	}
	if readable > 0 {
		out.Bitrate = bitrates / readable
	}
	return out
}

// ReleaseTrack is the proposal for one track, in playing order.
type ReleaseTrack struct {
	Length time.Duration
	Tags   Tags
}

// TrackRow is a track in the catalogue.
type TrackRow struct {
	Track
	Name   string // of the file
	Disc   int
	Number int
	Title  string
	Artist string
	Lyrics LyricsKind
}

// Entry is an album in the catalogue with all its files.
type Entry struct {
	Album   Album
	Tracks  []TrackRow
	Others  []File
	Lyrics  []LyricFile // the files of lyrics beside the tracks, by name
	Plain   Plain       // of them the plain ones (.txt), see Plain
	Picture Place       // where the cover is: a picture file or a track; Rel "" if none
	Cover   *Cover      // nil until read, and when reading failed
	// Loudless says that some track lacks loudness tags it could take (Z-04).
	Loudless bool
}

// Card is what a list of albums shows of one: the shelf, the cover wall.
type Card struct {
	Folder       string
	Artist       string
	Title        string
	Year         int
	Tracks       int
	Expected     int
	Problems     int
	Lyrics       int // tracks with lyrics
	Synced       int // of them with times
	Instrumental int // tracks marked instrumental
	Codec        string
	BitDepth     int // the highest of its tracks; 0 for lossy formats
	Cover        CoverKind
	Color        string // of the cover; "" if none was read
	ReleaseID    string // MusicBrainz; "" if the tags name none
	Genre        string // several are joined with "; "
	Length       time.Duration
	Added        time.Time
	Quality      Quality
	Words        Words
}

// Quality says how an album's sound is stored.
type Quality string

const (
	QualityHiRes    Quality = "hires"    // lossless, more than 16 bit
	QualityLossless Quality = "lossless" // lossless, CD
	QualityLossy    Quality = "lossy"
	QualityMixed    Quality = "mixed"
)

// Words says how far an album's lyrics reach.
type Words string

const (
	WordsSynced       Words = "synced"       // every sung track, with times
	WordsText         Words = "text"         // every sung track
	WordsInstrumental Words = "instrumental" // nothing is sung
	WordsPartial      Words = "partial"
	WordsMissing      Words = "missing"
)

// Cover is the small copy of an album's cover that pages show.
type Cover struct {
	Color string // the colour most of it has, "#a0b1c2"; "" if no picture could be made
	Thumb []byte // JPEG
}

// Note is what only Kontor knows about an album; the files do not say it.
type Note struct {
	Folder       string
	Added        time.Time
	Source       string   // where its tags came from, e.g. "MusicBrainz"
	Instrumental []string // names of the files without singing
}

// ExampleKind is a sort of album the path rules often treat apart.
type ExampleKind string

const (
	ExampleAlbum      ExampleKind = "album"
	ExampleSingle     ExampleKind = "single" // or EP
	ExampleDiscs      ExampleKind = "discs"  // more than one
	ExampleSampler    ExampleKind = "sampler"
	ExampleSoundtrack ExampleKind = "soundtrack"
)

// ExampleKinds are all of them, in the order pages show them.
var ExampleKinds = []ExampleKind{ExampleAlbum, ExampleSingle, ExampleDiscs, ExampleSampler, ExampleSoundtrack}

// LyricsKind says what lyrics a track has.
type LyricsKind int

const (
	LyricsNone         LyricsKind = iota
	LyricsPlain                   // text only
	LyricsSynced                  // lines with times
	LyricsInstrumental            // the text says only that there is no singing
)

// CoverKind says where an album's cover is.
type CoverKind string

const (
	CoverNone     CoverKind = ""
	CoverFile     CoverKind = "file"
	CoverEmbedded CoverKind = "embedded"
)

// Album is a row of the catalogue, read from the files. A folder with
// audio files is an album.
type Album struct {
	Folder       string
	Artist       string
	Title        string
	Comment      string // "limited edition"
	Year         int
	OriginalYear int
	Type         string // all types, e.g. "album; soundtrack"
	Label        string
	Country      string
	Genre        string
	ReleaseID    string
	Codec        string // "mixed" if the tracks differ
	Cover        CoverKind
	Length       time.Duration
	Tracks       int
	Expected     int // tracks the album should have; 0: the tags do not say
	Lyrics       int // tracks with lyrics
	Synced       int // of them with times
	Instrumental int // tracks whose lyrics say "instrumental"
	BitDepth     int // the highest of its tracks; 0 for lossy formats
	Problems     int // tracks that cannot be read
}

// HistoryName is how the history names an album, as change.Album does from the
// tags of a change: "Fog – Ann", without an artist "Fog".
func (a Album) HistoryName() string {
	if a.Artist == "" {
		return a.Title
	}
	return a.Title + " – " + a.Artist
}

// HintKind names a piece of maintenance an album may need (L-09).
type HintKind string

const (
	HintCase       HintKind = "case"       // the folder differs from the rules only in capitals
	HintFolder     HintKind = "folder"     // the path rules want another folder
	HintRule       HintKind = "rule"       // a special rule wants another folder; the album lies where the general one wants it
	HintNoPath     HintKind = "nopath"     // its tags lack what the path rules need
	HintTracks     HintKind = "tracks"     // tracks are missing
	HintUnreadable HintKind = "unreadable" // a track cannot be read
	HintDamaged    HintKind = "damaged"    // the sound of a file is not whole (Z-02)
	HintEnding     HintKind = "ending"     // an extension does not fit the content (#288)
	HintFake       HintKind = "fake"       // lossless files that look made from a lossy one (Z-10)
	HintCover      HintKind = "cover"      // no cover
	HintYear       HintKind = "year"       // no year, or one before 1900
	HintMixed      HintKind = "mixed"      // tracks in different formats
	HintNoID       HintKind = "noid"       // no MusicBrainz ID, so tags cannot be checked
	HintSound      HintKind = "sound"      // the tags name another recording than AcoustID hears (#290)
	HintLoudness   HintKind = "loudness"   // loudness tags lack on some or all tracks (Z-04)
	HintTwin       HintKind = "twin"       // the same MusicBrainz release in another folder too
	HintClash      HintKind = "clash"      // its release ID on another folder with other tracks
	HintBare       HintKind = "bare"       // a folder without music, not an album
	HintLyrics     HintKind = "lyrics"     // lyrics of the album left in a folder without music
	HintPlain      HintKind = "plain"      // plain lyrics (.txt): to become .lrc, or spare beside one
	HintNoLyrics   HintKind = "nolyrics"   // a sung track has no lyrics (Y-01)
)

// HintKinds are all kinds, in the order the maintenance page shows them.
var HintKinds = []HintKind{HintCase, HintFolder, HintRule, HintNoPath, HintTracks, HintUnreadable, HintDamaged, HintEnding, HintFake, HintSound, HintCover, HintYear, HintMixed, HintNoID, HintLoudness, HintTwin, HintClash, HintBare, HintLyrics, HintPlain, HintNoLyrics}

// CodecSum is the tracks of an album in one codec.
type CodecSum struct {
	Codec    string
	Tracks   int
	Bitrates int // their sum in kbit/s
	Rated    int // of them with a known bitrate
}

// Lossy is an album a better copy could be fetched of (Z-12).
type Lossy struct {
	Card    Card
	Codec   string // of its lossy tracks, CodecMixed if they differ; "" if only Fake says so
	Bitrate int    // their mean in kbit/s, 0: unknown
	Tracks  int    // how many are lossy
	Fake    Fake   // set if its lossless files look made from lossy ones
}

// Cutoff is where the sound of a file stops in the highs, measured once. All 0:
// there was not enough sound to tell. What it means, checks says.
type Cutoff struct {
	Hz   int     // the steepest fall from 10 kHz on
	Drop float64 // how far the level falls there, dB
	Rest float64 // the loudest band above, dB against the one below
}

// CutRule is what a measure must show to be suspect.
type CutRule struct {
	LowHz, HighHz int     // where the edge lies
	Drop          float64 // at least
	Rest          float64 // at most
}

// FolderCuts are the measures of the files of a folder.
type FolderCuts struct {
	Cuts   []Cutoff
	Hidden bool // the owner hid the folder while it measured like this
}

// CutFolders says of which folders the measures are meant.
type CutFolders int

const (
	CutAll      CutFolders = iota // every measured one
	CutSuspects                   // those with a suspect file
	CutHidden                     // of these the ones ever hidden
)

// Fake is how many lossless titles of an album look as if made from a lossy
// file.
type Fake struct {
	Suspect, Measured int
	Hz                int // where the suspects end, in the middle
}

// Wanted is where the path rules want an album, as the scan found it.
type Wanted struct {
	Path   string // "" when the rules want it where it is
	NoPath bool   // its tags lack what the rules need
	Rule   string // the special rule's condition, when the album lies where the general rule wants it
}

// Stray is what a leftover folder holds for an album elsewhere: lyrics
// for its tracks, Taken of them where one already lies beside the track.
type Stray struct {
	Album  string
	Lyrics int
	Taken  int
}

// Plain counts an album's plain lyrics (.txt, which Navidrome shows):
// Convert of them are the only lyrics of their track and become .lrc,
// Spare lie beside a .lrc (or other lyrics Navidrome prefers) and can go
// (Y-06).
type Plain struct {
	Convert int
	Spare   int
}

// Hint proposes one piece of maintenance for an album.
type Hint struct {
	Kind    HintKind
	Card    Card
	Want    string    // the folder the rules want, for HintCase, HintFolder and HintRule
	Files   int       // how many files a HintBare folder holds; lyrics for HintLyrics
	From    string    // the folder without music the lyrics lie in, for HintLyrics
	Taken   int       // of those lyrics, how many tracks already have one
	Plain   Plain     // the plain lyrics, for HintPlain
	Rule    string    // the special rule's condition, for HintRule
	Damaged []Damaged // the files, for HintDamaged
	// Misnamed are the files, for HintEnding.
	Misnamed []Misnamed
	Fake     Fake       // for HintFake
	Heard    []Misheard // for HintSound
}

// NoValue is why a file that was measured gets no loudness of its own.
type NoValue string

const (
	ValueSilent NoValue = "silent"
	ValueUnread NoValue = "unread" // nor does its album get one
)

// Loudness is what decoding an audio file once told (E-17).
type Loudness struct {
	LUFS    float64 // integrated loudness
	Peak    float64 // true peak, 1 is full scale
	Blocks  int     // blocks above the gate, its weight in the album; 0: silence
	Unknown bool    // the file does not decode
}
