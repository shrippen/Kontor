package main

// The wiring of the music.

import (
	"kontor/internal/checks"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/discogs"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	lyricsrv "kontor/internal/services/lyrics"
	"kontor/internal/services/prepare"
	"kontor/internal/services/waiting"
)

// wireMusic wires what takes in albums and keeps them, and returns the
// catalogue and the inbox, which the player needs too.
func (a *app) wireMusic(b *base) (*library.Service, *inbox.Service) {
	prep, in := wireInbox(b)
	a.fetch, a.artists = wireArtists(b, in)
	a.supply = newSupply(b, a.fetch)
	a.entries = wireEntries(b)
	lib := wireLibrary(b)
	lib.UseReleases(b.mb, b.set.ArtistLanguage, b.rules.Tags)
	lib.UseTags(b.set.Tags)

	a.runs, a.measures, a.follows = jobs.New(), jobs.New(), jobs.New()
	care := wireAlbumCare(b, lib, a.runs)
	lib.UseAnswers(repos.NewAnswers(b.db))
	a.artists.UseJobs(a.follows)
	useLoudness(care, b.set, b.rules.Tags, a.measures)
	useFingerprints(b, lib, care)

	a.prep, a.inbox, a.library, a.albumCare = prep, in, lib, care
	return lib, in
}

// wirePageWork wires what the pages have done to music and books once both
// are there, and the sign-in; it returns the lyrics.
func (a *app) wirePageWork(b *base, lib *library.Service) *lyricsrv.Service {
	a.pictureLooks = wirePictures(b, lib)
	a.trashLooks = countTrash(a.history)
	a.care = bookcare.New(a.books, a.originals)
	a.words, a.sweeps = jobs.New(), jobs.New()
	a.lyrics = wireLyrics(b, a.words, a.sweeps)
	a.auth = newAuth(b.db, b.set.OIDC, b.keys)
	return a.lyrics
}

// judge is what checks knows about a replacement (Z-12).
var judge = prepare.Judge{Measurable: checks.MayBeFaked, Shortfalls: checks.Shortfalls}

// wireInbox wires what takes in albums, with what the settings ask of it.
func wireInbox(b *base) (*prepare.Planner, *inbox.Service) {
	set := b.set
	var words prepare.Lyrics
	if set.Lyrics {
		words = songsOf(b.songs, set)
	}
	albums := repos.NewAlbums(b.db)
	prep := prepare.New(b.folders, b.mb, words, b.changes, albums, b.rules)
	useGenres(prep, set, b.lastfm, b.outside)
	prep.UseArchive(b.covers, coverart.ErrPicture)
	prep.Remember(repos.NewAnswers(b.db), set.AnswersFor, set.MissesFor)
	useSound(prep, set)
	useFingerprint(prep, set, b.acoustID, b.outside)
	prep.UseJudge(judge)
	// Without ffmpeg a replacement says that nobody measured it (Z-12), and an
	// old MP3 that may be cut counts as cut (E-13).
	if spectrum, err := ffmpeg.New(ffmpeg.Program); err == nil {
		prep.UseSpectrum(spectrum)
		prep.UseEars(spectrum)
	}
	return prep, inbox.New(prep, b.folders, b.changes, repos.NewMatches(b.db), albums, b.rules, b.queue)
}

// wireEntries wires the entries the owner makes for what no release fits.
func wireEntries(b *base) *waiting.Service {
	entries := waiting.New(b.folders, repos.NewDrafts(b.db), repos.NewMatches(b.db), b.mb, b.queue)
	if token := b.keys.Get(discogsEnv); token != "" {
		entries.UseDiscogs(discogs.New(nil, token))
		b.outside.use(model.ServiceDiscogs, "")
	}
	return entries
}

// wireLibrary wires the catalogue of the music.
func wireLibrary(b *base) *library.Service {
	lib := library.New(repos.NewAlbums(b.db), repos.NewMark(b.db), b.folders, b.rules.Paths)
	lib.UseChanges(b.changes, b.queue)
	b.changes.OnApplied(lib.Changed)
	return lib
}

// wireAlbumCare wires what changes many albums at once, with the guard of
// their loudness.
func wireAlbumCare(b *base, lib *library.Service, runs *jobs.Queue) *albumcare.Service {
	care := albumcare.New(lib, repos.NewAlbums(b.db), b.folders, b.rules.Paths)
	care.UseTags(b.set.Tags)
	care.UseChanges(b.changes, b.queue)
	care.UseRuns(repos.NewChanges(b.db), runs)
	return care
}

// countTrash returns the queue that looks what lies in the trashes.
func countTrash(changeLog *history.Service) *jobs.Queue {
	looks := jobs.New()
	changeLog.UseCounts(looks)
	return looks
}

// wirePictures lets the owner choose covers and artist pictures, and returns
// the queue of the searches.
func wirePictures(b *base, lib *library.Service) *jobs.Queue {
	set := b.set
	looks := jobs.New()
	lib.UsePictures(library.Pictures{
		Offers: repos.NewOffers(b.db), Answers: repos.NewAnswers(b.db), Sources: b.covers, Looks: looks,
		AnswersFor: set.AnswersFor, MissesFor: set.MissesFor, Tidy: set.Tidy,
	})
	return looks
}
