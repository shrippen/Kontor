package web

// mbKind is what a page of MusicBrainz is about.
type mbKind string

const (
	mbArtist    mbKind = "artist"
	mbRelease   mbKind = "release"
	mbGroup     mbKind = "release-group"
	mbRecording mbKind = "recording"
)

const mbSite = "https://musicbrainz.org/"

// mbURL is where MusicBrainz shows what has this ID.
//
//	mbURL(mbRelease, "8f2e…") -> "https://musicbrainz.org/release/8f2e…"
func mbURL(kind mbKind, id string) string { return mbSite + string(kind) + "/" + id }

// templateMBURL is mbURL for the templates, which write the kind as text.
func templateMBURL(kind, id string) string { return mbURL(mbKind(kind), id) }
