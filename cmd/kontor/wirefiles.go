package main

// The wiring of what writes and fetches: changes, lyrics, plugins.

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"kontor/internal/drivers/lyrics"
	"kontor/internal/drivers/rsync"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	lyricsrv "kontor/internal/services/lyrics"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"
)

// wireChanges wires what alters the files of all libraries, and its history.
// The first service is that of the music.
func wireChanges(d *sql.DB, dir string, set settings.Settings, folders files.Folders, queue *jobs.Queue) (*change.Service, change.Libraries, *library.Refresh, *history.Service) {
	mode := apply.Writable
	if set.ReadOnly {
		mode = apply.ReadOnly
	}
	writer := newWriter(folders, mode)
	writer.KeepLanes(booksOf(set))
	log := repos.NewChanges(d)
	changes := change.New(log, repos.NewMark(d), writer, folders)

	refresh := newRefresh(set)
	if refresh != nil {
		changes.OnApplied(refresh.Changed)
	}
	libraries := newLibraries(d, dir, set, mode, changes)
	return changes, libraries, refresh, history.New(libraries, log, queue)
}

// newWriter wires what writes in the music folders; without rsync it refuses
// to move files between file systems.
func newWriter(folders files.Folders, mode apply.Mode) *apply.Writer {
	writer := apply.New(folders, mode)
	copier, err := rsync.New(rsync.Program)
	if err != nil {
		slog.Debug("files stay on their file system", "err", err)
		return writer
	}
	// A stop of the program must not turn a change around: as after any
	// crash, the next start finishes it.
	writer.UseCopy(func(from, to string) error { return copier.Copy(context.Background(), from, to) })
	return writer
}

// newFetch wires the service that gets albums through plugins.
func newFetch(d *sql.DB, dir string, set settings.Settings, changes *change.Service, name fetch.Namer) *fetch.Service {
	mode := fetch.Fetching
	if set.ReadOnly {
		mode = fetch.ReadOnly
	}
	// The plugins get absolute folders: they work in their own.
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return fetch.New(fetch.Parts{
		Downloads: repos.NewDownloads(d), Plugins: repos.NewPlugins(d), Albums: repos.NewAlbums(d), Matches: repos.NewMatches(d),
		Changes: changes, Inbox: set.Folders(), Name: name, Dir: filepath.Join(abs, pluginDir), Staging: filepath.Join(abs, stagingDir),
		Secret: os.Getenv(secretEnv), Mode: mode, Keep: ownFolders(abs, set),
	})
}

// ownFolders are those of Kontor and its libraries, closed to plugins.
func ownFolders(dir string, set settings.Settings) []string {
	out := []string{dir}
	add := func(folders files.Folders) {
		for _, folder := range folders {
			out = append(out, folder)
		}
	}

	add(set.Folders())
	for _, library := range set.Libraries {
		add(bookFolders(dir, set, library))
	}
	return out
}

// newLyrics wires the client of the sources of lyrics, with what it keeps of
// their answers. A nil http is the real one.
func newLyrics(d *sql.DB, set settings.Settings, client *http.Client) *lyrics.Client {
	out := lyrics.New(client)
	out.Remember(repos.NewAnswers(d).For(set.AnswersFor, set.MissesFor))
	return out
}

// songsOf is how an import looks for lyrics: only sources that can be sure.
func songsOf(client *lyrics.Client, set settings.Settings) prepare.Lyrics {
	order := lyrics.Naming(set.LyricsSources)
	return func() prepare.Songs { return client.Start(order) }
}

// lyricsTasks makes the tasks of the lyrics in a run over many albums.
func lyricsTasks(words *lyricsrv.Service) func(folder string, data []byte) func(run int64) error {
	return func(folder string, data []byte) func(run int64) error {
		do := words.ManyTask(folder, data)
		return func(run int64) error {
			err := do(run)
			if errors.Is(err, lyricsrv.ErrStale) {
				return library.ErrStale // the run says "changed since"
			}
			return err
		}
	}
}

// wireLyrics wires the lyrics of the music; they have a queue of their own,
// as asking the sources takes long.
func wireLyrics(d *sql.DB, set settings.Settings, folders files.Folders, client *lyrics.Client, changes *change.Service, queue, sweeps *jobs.Queue, outside *outsideServices) *lyricsrv.Service {
	mode := lyricsrv.Writable
	if set.ReadOnly {
		mode = lyricsrv.ReadOnly
	}
	order := set.LyricsSources
	if len(order) > 0 {
		outside.use(model.ServiceLyrics, "")
	}
	return lyricsrv.New(lyricsrv.Parts{Albums: repos.NewAlbums(d), Store: repos.NewLyrics(d), Changes: changes, Folders: folders,
		Queue: queue, Sweeps: sweeps, Songs: func() lyricsrv.Songs { return client.Start(order) }, Mode: mode})
}
