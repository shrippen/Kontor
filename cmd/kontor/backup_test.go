package main

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// Only the libraries of audiobooks know the originals, and only if "backup"
// names them.
func TestBackupFolder(t *testing.T) {
	library := settings.Library{Name: "books", Library: "/a/books", Trash: "/a/trash-books"}
	set := settings.Settings{Inbox: "/a/in", Library: "/a/music", Trash: "/a/trash", Libraries: []settings.Library{library}}
	if folder, there := bookFolders("/config", set, library)[model.RootBackup]; there {
		t.Errorf("not set: %q", folder)
	}

	set.Backup = "/a/backup/"
	if folder := bookFolders("/config", set, library)[model.RootBackup]; folder != "/a/backup" {
		t.Errorf("books: %q", folder)
	}
	if folder, there := set.Folders()[model.RootBackup]; there {
		t.Errorf("music: %q", folder)
	}
}
