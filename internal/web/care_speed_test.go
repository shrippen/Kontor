package web_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The list of 3000 books, 2000 that can move and 1000 that wait with their
// advice at each, answers within the budget.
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

	body := folderList(t, server)
	t.Logf("%d bytes, %d to move, %d with advice", len(body), strings.Count(body, `name="buch"`), strings.Count(body, "hint-card is-row"))
	timed(t, server, fixPage+"?art=book.folder")
	timed(t, server, fixPage+"?art=book.asin")
	timed(t, server, "/wartung")
}
