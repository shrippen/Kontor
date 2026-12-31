package web

import (
	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// keyMeaning is what the key of a job names.
type keyMeaning int

const (
	keyNone     keyMeaning = iota // or nothing a reader knows
	keyFolder                     // a folder: its name
	keyAlbum                      // a folder of the music library: its title
	keyLibrary                    // a library of audiobooks, to be put right
	keyBook                       // a library and the folder of a book in it
	keyShelf                      // a library, "" the music
	keyChange                     // a change of the history
	keyDownload                   // a download
	keySeries                     // a library and one of its series, see services/volumes
	keyPicture                    // an album or an artist, as library.Pictured tells
)

// jobText is how the page says a kind of job: activity.job.<text>.
type jobText struct {
	text     string
	link     string
	key      keyMeaning
	progress progress // nil: its run keeps no count
}

// progress is how far a running job is.
type progress func(*server, work) (done, total int)

// choreLinks is where each chore shows what it finds: activity.chore.<chore>.
var choreLinks = map[model.Chore]string{
	model.ChoreSound:   "/wartung",
	model.ChoreDoubles: "/wartung",
	model.ChoreFakes:   "/wartung",
	model.ChoreTags:    "/wartung",
	model.ChoreRevised: revisedPath,
	model.ChoreBackup:  healthPage,
	model.ChoreMeasure: healthPage,
	model.ChoreReport:  healthPage,
	model.ChoreRepair:  historyPath,
	model.ChoreVolumes: "/",
	model.ChoreArtists: watchedPath,
	model.ChoreInbox:   "/eingang",
	model.ChoreBooks:   "/eingang",
}

// jobTexts has a row for each kind of job; a test finds one that lacks.
var jobTexts = map[jobs.Kind]jobText{
	kindScan: {text: "scan", link: "/", key: keyShelf,
		progress: (*server).scanning},
	kindDownload: {text: "download", link: getPath, key: keyDownload,
		progress: (*server).downloading},

	"inbox.preview":   {"preview", "/eingang", keyFolder, nil},
	"inbox.store":     {"store", "/eingang", keyFolder, nil},
	"inbox.storeall":  {"storeall", "/eingang", keyNone, nil},
	"inbox.move":      {"move", "/eingang", keyFolder, nil},
	"inbox.trash":     {"trash", "/eingang", keyFolder, nil},
	"inbox.split":     {"split", "/eingang", keyFolder, nil},
	"inbox.search":    {"search", "/eingang", keyFolder, nil},
	"inbox.recheck":   {"recheck", "/eingang", keyNone, nil},
	"inbox.pair":      {"read", "/eingang", keyFolder, nil},
	"inbox.void":      {"void", "/eingang", keyFolder, nil},
	"waiting.read":    {"read", "/eingang", keyFolder, nil},
	"waiting.check":   {"ask", "/eingang", keyFolder, nil},
	"waiting.discogs": {"ask", "/eingang", keyFolder, nil},

	"preview": {text: "bookpreview", link: "/eingang", key: keyFolder,
		progress: (*server).joining},
	"store":       {"bookstore", "/eingang", keyFolder, nil},
	"tidy":        {"tidy", "/eingang", keyNone, nil},
	"recheck":     {"recheck", "/eingang", keyNone, nil},
	"lane":        {"move", "/eingang", keyFolder, nil},
	"length":      {"ask", "/eingang", keyFolder, nil},
	"audible":     {"ask", "/eingang", keyFolder, nil},
	"musicbrainz": {"ask", "/eingang", keyFolder, nil},

	"fix": {text: "fix", link: "/wartung", key: keyLibrary,
		progress: (*server).fixing},
	"edit":       {"book.plan", "/wartung", keyBook, nil},
	"edit.write": {"book.write", "/wartung", keyBook, nil},
	"look":       {"look", "/wartung", keyLibrary, nil},
	"originals": {text: "originals.check", link: originalsPath,
		progress: (*server).checking},
	"originals.read":   {"originals.read", originalsPath, keyNone, nil},
	"originals.retire": {"originals.retire", originalsPath, keyFolder, nil},
	"originals.retire-all": {text: "originals.retire", link: originalsPath,
		progress: (*server).retiring},

	"history.undo":  {"undo", historyPath, keyChange, nil},
	"history.retry": {"retry", historyPath, keyChange, nil},
	"history.trash": {"count", trashPath, keyNone, nil},

	"library.edit":     {"edit", "/bibliothek", keyAlbum, nil},
	"library.ending":   {"ending", "/bibliothek", keyAlbum, nil},
	"library.pictures": {"pictures", "/bibliothek", keyPicture, nil},
	"library.look":     {"looks", "/bibliothek", keyPicture, nil},
	"library.compare":  {"compare", "/bibliothek", keyAlbum, nil},
	"library.wanted":   {"wanted", "/bibliothek", keyNone, nil},
	"example":          {"example", rulesPath, keyNone, nil},

	"library.loudness": {text: "loudness", link: loudPath,
		progress: (*server).measuring},
	"library.many.plan": {"many.plan", manyPath, keyNone, nil},
	"library.many.run": {text: "many.run", link: manyPath,
		progress: (*server).runningMany},
	"library.many.form": {"many.plan", manyPath, keyNone, nil},
	"library.spellings": {"spellings", spellingsPath, keyNone, nil},

	"lyrics.search":      {"lyrics.search", lyricsPath, keyAlbum, nil},
	"lyrics.write":       {"lyrics.write", lyricsPath, keyAlbum, nil},
	"lyrics.search.many": {"lyrics.search", manyWordsPath, keyNone, nil},

	"watch.search":    {"watch.search", watchedPath, keyNone, nil},
	"watch.releases":  {"watch.releases", watchedPath, keyNone, nil},
	"discover.search": {"discover", discoverPath, keyNone, nil},
	"concerts.search": {"concerts", concertsPath, keyNone, nil},

	"volumes.one": {"volumes", booksPath, keySeries, nil},
	"volumes.all": {"volumes", booksPath, keySeries, nil},
}
