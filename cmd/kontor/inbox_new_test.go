package main

import (
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
)

// newInbox gives a an inbox and its planner of its own, as wireInbox does.
func (a *app) newInbox(folders files.Folders, mb *musicbrainz.Client, words prepare.Lyrics, matches *repos.Matches, rules prepare.Rules) {
	albums := repos.NewAlbums(a.db)
	a.prep = prepare.New(folders, mb, words, a.changes, albums, rules)
	a.prep.UseJudge(judge)
	a.inbox = inbox.New(a.prep, folders, a.changes, matches, albums, rules, a.queue)
}
