package model

// Chore is a run Kontor does by itself, besides the queues of what is asked
// for and the scans, which tell of themselves.
type Chore string

const (
	ChoreSound   Chore = "sound"   // damaged files
	ChoreDoubles Chore = "doubles" // the same recording twice
	ChoreFakes   Chore = "fakes"   // lossless files made from lossy ones
	ChoreTags    Chore = "tags"    // tags against the sound
	ChoreRevised Chore = "revised" // entries MusicBrainz changed
	ChoreBackup  Chore = "backup"
	ChoreMeasure Chore = "measure" // the disks
	ChoreReport  Chore = "report"
	ChoreRepair  Chore = "repair"  // of changes a crash cut short
	ChoreVolumes Chore = "volumes" // of series of audiobooks
	ChoreArtists Chore = "artists"
	ChoreInbox   Chore = "inbox"
	ChoreBooks   Chore = "books" // the inbox of the audiobooks
)

// Chores are all of them.
var Chores = []Chore{ChoreSound, ChoreDoubles, ChoreFakes, ChoreTags, ChoreRevised, ChoreBackup,
	ChoreMeasure, ChoreReport, ChoreRepair, ChoreVolumes, ChoreArtists, ChoreInbox, ChoreBooks}
