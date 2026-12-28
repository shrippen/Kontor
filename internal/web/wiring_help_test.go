package web_test

import (
	"database/sql"
	"errors"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
)

// asKontor wires what the pages take from each other's services, as cmd/kontor
// does, and returns the services on health and lyrics.
func asKontor(t *testing.T, d *sql.DB, folders files.Folders, changes *change.Service, lib *library.Service, in *inbox.Service, novels *books.Service, care *bookcare.Care, past *history.Service) (*health.Service, *lyrics.Service) {
	t.Helper()
	state, texts := healthOf(t, d, folders), lyricsOf(t, d, folders, changes)
	orderSources(state, lib, in, novels, care, past)
	lib.UseTasks(library.ForWords, lyricsTasks(texts))
	return state, texts
}

// orderSources hands the service on health what it says by whether all is in
// order, as cmd/kontor does. What is not over a test of the page on health may fake.
func orderSources(state *health.Service, lib *library.Service, in *inbox.Service, novels *books.Service, care *bookcare.Care, past *history.Service) {
	state.Libraries = novels.Names()
	from := &state.From
	from.Shut = func(name string) (model.Shut, error) {
		if name == model.MusicLibrary {
			return lib.Shut()
		}
		return novels.Shut(name)
	}
	stuck := from.NotOver // what a test of the page on health says is not over
	from.NotOver = func() (model.NotOver, error) {
		if out, err := stuck(); err != nil || out.Count > 0 {
			return out, err
		}
		return past.NotOver()
	}
	from.Failed = past.Failed
	from.Block = func() (health.Block, string, error) {
		block, why, err := in.Halt()
		switch block {
		case "":
			return health.BlockNone, "", err
		case inbox.BlockShut, inbox.BlockLane:
			return health.BlockFolders, why, err
		}
		return health.BlockOther, why, err
	}
	from.Scan = func() (bool, string) {
		scan := lib.Progress()
		return scan.Running, scan.Err
	}
	from.LanesShut, from.Unmoved = in.Shut, in.Failing
	from.BookGaps, from.BookHalts, from.Failing = care.Gaps, novels.Halts, novels.Failing
}

// lyricsTasks is that of cmd/kontor.
func lyricsTasks(words *lyrics.Service) func(folder string, data []byte) func(run int64) error {
	return func(folder string, data []byte) func(run int64) error {
		do := words.ManyTask(folder, data)
		return func(run int64) error {
			err := do(run)
			if errors.Is(err, lyrics.ErrStale) {
				return library.ErrStale
			}
			return err
		}
	}
}
