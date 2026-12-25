package web_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The list of 3000 books, 2000 that can move and 1000 that wait with their
// advice at each, answers within the budget; so it does with as many in the inbox.
func TestSpeedCare(t *testing.T) {
	skipRaced(t)

	server, service, _, root := fixing(t, nil)
	for i := range 3000 {
		title := fmt.Sprintf("Book %d", i)
		if i%3 == 0 {
			title = fmt.Sprintf("Twice %d", i/6) // two books want one folder
		}
		author := fmt.Sprintf("Author %d", i/6%200)
		testkit.Audio(t, filepath.Join(root, author, fmt.Sprintf("old %d", i), "a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {author}})
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}

	manyWait(t, databases[server])
	body := folderList(t, server)
	t.Logf("%d bytes, %d to move, %d with advice", len(body), strings.Count(body, `name="buch"`), strings.Count(body, "hint-card is-row"))
	timed(t, server, fixPage+"?art=book.folder")
	timed(t, server, fixPage+"?art=book.folder&seite=9&wartet=4")
	timed(t, server, fixPage+"?art=book.asin")
	timed(t, server, "/wartung")
}

// manyWait has 1000 books of 30 files wait in the inbox, all for a full disk.
func manyWait(t *testing.T, d *sql.DB) {
	t.Helper()
	waiting := repos.NewWaitingBooks(d)
	look, err := waiting.Look()
	if err != nil {
		t.Fatal(err)
	}
	files := make([]model.BookFile, 30)
	for i := range files {
		name := fmt.Sprintf("%02d.mp3", i)
		files[i] = model.BookFile{File: model.File{Name: name, Size: 1}, Said: &model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}}}
	}
	for i := range 1000 {
		entry := model.BookEntry{Folder: fmt.Sprintf("auto/Audiobooks/%03d", i), Audio: len(files), Files: files}
		if _, err := waiting.Put(look, model.WaitingBook{Library: "Novels & Plays", BookEntry: entry}, repos.DropPreview); err != nil {
			t.Fatal(err)
		}
		if err := waiting.Change(entry.Folder, func(book *model.WaitingBook) error {
			book.Auto = &model.BookAuto{Held: model.HeldRetry, Flaw: "no room"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
