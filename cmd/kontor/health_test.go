package main

import (
	"errors"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/health"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
	"kontor/internal/testkit"
)

// What keeps the music from being imported reaches the service on health:
// folders nobody may look into as such, all else with its reason.
func TestMusicBlock(t *testing.T) {
	config(t, testkit.Folders(t), false)
	a := opened(t)
	told := func(want health.Block, reason string) {
		t.Helper()
		if got, why, err := a.musicBlock(); got != want || why != reason || err != nil {
			t.Errorf("told %v %q, %v, want %v %q", got, why, err, want, reason)
		}
	}
	told(health.BlockNone, "")
	a.changes.Refuse(errors.New("the disk is gone"))
	told(health.BlockOther, "the disk is gone")
	if err := repos.NewAlbums(a.db).SetShut(model.Shut{"Ann"}); err != nil {
		t.Fatal(err)
	}
	told(health.BlockFolders, "")
}

// A run over many albums is told in its own words that an album changed since.
func TestLyricsTasksStale(t *testing.T) {
	config(t, testkit.Folders(t), false)
	a := opened(t)
	if err := repos.NewAlbums(a.db).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Sea"}}}); err != nil {
		t.Fatal(err)
	}
	data, err := lyrics.TaskData(lyrics.WordsSure, "x")
	if err != nil {
		t.Fatal(err)
	}
	if err := lyricsTasks(a.lyrics)("Ann/Sea", data)(1); !errors.Is(err, library.ErrStale) {
		t.Error(err)
	}
}
