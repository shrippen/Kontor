package model

// Choice is why an import took its release (#291). The text is origin.why.<choice>.
type Choice string

const (
	ChoiceSure      Choice = "sure"      // Kontor found it sure and took it in by itself
	ChoiceNamed     Choice = "named"     // by itself: a file named it among equal ones
	ChoicePreferred Choice = "preferred" // by itself: prefer_release put it before equal ones
	ChoicePicked    Choice = "picked"    // the owner took one of the search
	ChoiceEntered   Choice = "entered"   // the owner gave its ID
	ChoiceBootleg   Choice = "bootleg"   // no release: from bootleg
	ChoiceOwnTags   Choice = "own"       // no release: the files keep their tags
)

// Reason says something of a release the search found. The text is origin.reason.<reason>.
type Reason string

const (
	ReasonSource      Reason = "source"      // the page the folder comes from names it
	ReasonFingerprint Reason = "fingerprint" // only the sound led to it (AcoustID)
	ReasonWide        Reason = "wide"        // only the wider search found it
	ReasonUntold      Reason = "untold"      // the tags name no album or artist
	ReasonTied        Reason = "tied"        // another edition matches as well
	ReasonNamed       Reason = "named"       // ahead of equal ones as the tags name it
	ReasonPreferred   Reason = "preferred"   // ahead of equal ones by preference
	ReasonUnscored    Reason = "unscored"    // it could not be scored
)

// ReportRelease is one release of an import's search, the chosen one among them.
type ReportRelease struct {
	ID      string   `json:"id"`
	Title   string   `json:"title,omitempty"`
	Artist  string   `json:"artist,omitempty"`
	Year    int      `json:"year,omitempty"`
	Country string   `json:"country,omitempty"`
	Format  string   `json:"format,omitempty"`
	Percent int      `json:"percent,omitempty"` // the match; of an unscored one 0
	Missing int      `json:"missing,omitempty"` // tracks the folder lacked
	Reasons []Reason `json:"reasons,omitempty"`
}

// FieldSource says where a field of the tags, the cover or the lyrics come from.
// The text is origin.source.<source>.
type FieldSource string

const (
	SrcMusicBrainz FieldSource = "musicbrainz"
	SrcFile        FieldSource = "file"     // as the file of the inbox had it
	SrcRule        FieldSource = "rule"     // a rule of kontor.yaml
	SrcOwner       FieldSource = "owner"    // protected by the owner in the album replaced or completed
	SrcLastFM      FieldSource = "lastfm"   // genres
	SrcMeasured    FieldSource = "measured" // loudness, tempo, key
	SrcBootleg     FieldSource = "bootleg"  // the mark of an album from bootleg
	SrcLyrics      FieldSource = "lyrics"   // a source of lyrics, named by FieldFrom.Detail
	SrcFolder      FieldSource = "folder"   // a file of the inbox folder that came along
	SrcEmbedded    FieldSource = "embedded" // a picture inside the tracks
	SrcThere       FieldSource = "there"    // the album completed had it
	SrcArchive     FieldSource = "coverart" // the Cover Art Archive
)

// The fields of a report that are files, not tags: tag names are upper case.
const (
	FieldCover  = "cover"
	FieldLyrics = "lyrics"
)

// FieldFrom is one source of a field, and which tracks have it from there.
type FieldFrom struct {
	Source FieldSource `json:"source"`
	Detail string      `json:"detail,omitempty"` // of lyrics the source, of a cover the file
	// Tracks names them ("3", "2.4"), only if the field has several sources or
	// some tracks none.
	Tracks []string `json:"tracks,omitempty"`
}

// FieldOrigin is where one field comes from. No values: the tags have them.
type FieldOrigin struct {
	Name string      `json:"name"`
	From []FieldFrom `json:"from"`
}

// ArchiveAnswer is what the Cover Art Archive said to an album without a
// cover; "" means it was not asked. The text is inbox.cover.<answer>.
type ArchiveAnswer string

const (
	ArchiveFound  ArchiveAnswer = "found"
	ArchiveNone   ArchiveAnswer = "none"
	ArchiveFailed ArchiveAnswer = "failed" // no answer, or no usable picture
	// ArchiveBlocked: the album joined has a broken file with the cover's name.
	ArchiveBlocked ArchiveAnswer = "blocked"
)

// ImportReport is why an import took its release and where each field comes
// from (#291). It is a record kept with the change.
type ImportReport struct {
	Why    Choice         `json:"why"`
	Chosen *ReportRelease `json:"chosen,omitempty"` // nil: no release
	// Candidates are the best releases of the search, best first.
	Candidates []ReportRelease `json:"candidates,omitempty"`
	Fields     []FieldOrigin   `json:"fields,omitempty"`
	Archive    ArchiveAnswer   `json:"archive,omitempty"`
	NoGenres   string          `json:"no_genres,omitempty"` // why asking for genres failed
}
