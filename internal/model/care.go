package model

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
