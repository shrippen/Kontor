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
	text string
	link string
	key  keyMeaning
}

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
	kindScan:     {"scan", "/", keyShelf},
	kindDownload: {"download", getPath, keyDownload},

	"inbox.preview":   {"preview", "/eingang", keyFolder},
	"inbox.store":     {"store", "/eingang", keyFolder},
	"inbox.storeall":  {"storeall", "/eingang", keyNone},
	"inbox.move":      {"move", "/eingang", keyFolder},
	"inbox.trash":     {"trash", "/eingang", keyFolder},
	"inbox.split":     {"split", "/eingang", keyFolder},
	"inbox.search":    {"search", "/eingang", keyFolder},
	"inbox.recheck":   {"recheck", "/eingang", keyNone},
	"inbox.pair":      {"read", "/eingang", keyFolder},
	"inbox.void":      {"void", "/eingang", keyFolder},
	"waiting.read":    {"read", "/eingang", keyFolder},
	"waiting.check":   {"ask", "/eingang", keyFolder},
	"waiting.discogs": {"ask", "/eingang", keyFolder},

	"preview":     {"bookpreview", "/eingang", keyFolder},
	"store":       {"bookstore", "/eingang", keyFolder},
	"tidy":        {"tidy", "/eingang", keyNone},
	"recheck":     {"recheck", "/eingang", keyNone},
	"lane":        {"move", "/eingang", keyFolder},
	"length":      {"ask", "/eingang", keyFolder},
	"audible":     {"ask", "/eingang", keyFolder},
	"musicbrainz": {"ask", "/eingang", keyFolder},

	"fix":                  {"fix", "/wartung", keyLibrary},
	"edit":                 {"book.plan", "/wartung", keyBook},
	"edit.write":           {"book.write", "/wartung", keyBook},
	"look":                 {"look", "/wartung", keyLibrary},
	"originals":            {"originals.check", originalsPath, keyNone},
	"originals.read":       {"originals.read", originalsPath, keyNone},
	"originals.retire":     {"originals.retire", originalsPath, keyFolder},
	"originals.retire-all": {"originals.retire", originalsPath, keyNone},

	"history.undo":  {"undo", historyPath, keyChange},
	"history.retry": {"retry", historyPath, keyChange},
	"history.trash": {"count", trashPath, keyNone},

	"library.edit":     {"edit", "/bibliothek", keyAlbum},
	"library.ending":   {"ending", "/bibliothek", keyAlbum},
	"library.pictures": {"pictures", "/bibliothek", keyPicture},
	"library.look":     {"looks", "/bibliothek", keyPicture},
	"library.compare":  {"compare", "/bibliothek", keyAlbum},
	"library.wanted":   {"wanted", "/bibliothek", keyNone},
	"example":          {"example", rulesPath, keyNone},

	"library.loudness":  {"loudness", loudPath, keyNone},
	"library.many.plan": {"many.plan", manyPath, keyNone},
	"library.many.run":  {"many.run", manyPath, keyNone},
	"library.many.form": {"many.plan", manyPath, keyNone},
	"library.spellings": {"spellings", spellingsPath, keyNone},

	"lyrics.search":      {"lyrics.search", lyricsPath, keyAlbum},
	"lyrics.write":       {"lyrics.write", lyricsPath, keyAlbum},
	"lyrics.search.many": {"lyrics.search", manyWordsPath, keyNone},

	"watch.search":    {"watch.search", watchedPath, keyNone},
	"watch.releases":  {"watch.releases", watchedPath, keyNone},
	"discover.search": {"discover", discoverPath, keyNone},

	"volumes.one": {"volumes", booksPath, keySeries},
	"volumes.all": {"volumes", booksPath, keySeries},
}
