package web_test

import (
	"fmt"
	"html"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// takenCases are all that may be behind a place that is taken.
var takenCases = []string{"care.case.taken.offered.text", "care.case.taken.listed.text", "care.case.taken.swapped.text", "care.case.taken.title.text",
	"care.case.taken.rule.text", "care.case.taken.copy.text", "care.case.parts.m4b.text", "care.case.parts.join.text"}

// The advice stands once for a reason, however many books wait for it, with all
// its cases. A long list has its button below it too.
func TestAdviceOnce(t *testing.T) {
	server, service, _, root := fixing(t, nil)
	titles := map[string]string{"Ann/x": "Twice", "Ann/y": "Twice", "Ann/u": "Both", "Ann/v": "Both"}
	for i := range 7 {
		titles[fmt.Sprintf("Ann/old %d", i)] = fmt.Sprintf("Book %d", i)
	}
	for folder, title := range titles {
		testkit.Audio(t, filepath.Join(root, folder, "a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}

	body := html.UnescapeString(folderList(t, server))
	said := func(key string) int { return strings.Count(body, i18n.T(i18n.Pick("de"), key)) }
	for _, key := range takenCases {
		if n := said(key); n != 1 {
			t.Errorf("%s: %d times", key, n)
		}
	}
	if n := strings.Count(body, "<summary>Was tun bei"); n != 1 {
		t.Errorf("%d folds of advice", n)
	}
	if said("care.safe.more") != 2 { // at the top, and with the same book twice
		t.Errorf("the warning %d times", said("care.safe.more"))
	}
	if n := strings.Count(body, "hint-card is-row"); n != 4 {
		t.Errorf("%d books wait", n)
	}
	if n := strings.Count(body, ">Ausgewählte verschieben<"); n != 2 {
		t.Errorf("%d buttons on a long list", n)
	}
}

// Books that lie crosswise are told so however their folders are in each
// other's way, on the list of texts too.
func TestAdviceCrosswise(t *testing.T) {
	const desc = fixPage + "?art=book.desc"
	for name, c := range map[string]struct {
		one, two string // folders, each of a book whose title is the other's name
		page     string
	}{
		"the same folder": {"Ann/Fog", "Ann/Sea", fixPage + "?art=book.folder"},
		"one below":       {"Ann/Fog", "Ann/Sea/Alt", fixPage + "?art=book.folder"},
		"other case":      {"Ann/Fog", "Ann/sea", fixPage + "?art=book.folder"},
		"texts":           {"Ann/Fog", "Ann/Sea", desc},
	} {
		t.Run(name, func(t *testing.T) {
			server, service, _, root := fixing(t, map[string]string{c.one: "\xfc", c.two: "\xfc"})
			for folder, title := range map[string]string{c.one: "Sea", c.two: "Fog"} {
				testkit.Audio(t, filepath.Join(root, folder, "a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
			}
			if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
				t.Fatal(err)
			}

			folderList(t, server)
			body := html.UnescapeString(says(t, server, c.page))
			for _, key := range takenCases {
				if !strings.Contains(body, i18n.T(i18n.Pick("de"), key)) {
					t.Errorf("no %s", key)
				}
			}
		})
	}
}
