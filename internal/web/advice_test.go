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

// The advice stands once for a reason, however many books wait for it, and
// without the cases they cannot be. A long list has its button below it too.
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
	for _, key := range []string{"care.case.taken.listed.text", "care.case.taken.title.text", "care.case.taken.rule.text",
		"care.case.taken.copy.text", "care.case.parts.m4b.text", "care.case.parts.join.text"} {
		if n := said(key); n != 1 {
			t.Errorf("%s: %d times", key, n)
		}
	}
	if n := strings.Count(body, "<summary>Was tun bei"); n != 1 {
		t.Errorf("%d folds of advice", n)
	}
	if said("care.case.taken.offered.text")+said("care.case.taken.swapped.text") != 0 {
		t.Error("told of a book to move first, or to swap: there is none")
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
