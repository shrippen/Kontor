package web

import (
	"bytes"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

// A folder held for a tag that would be lost names file and tag in the words
// of an edit.
func TestInboxNamesUnfit(t *testing.T) {
	r := inbox.Result{Found: model.Found{Folder: "auto/Fog", Problem: model.FolderProblem{Kind: model.ProblemUnfit, File: "01.m4a", Text: "MOOD:2"}}}
	var page bytes.Buffer
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.String(), "01.m4a: Beim Schreiben ginge der Tag „MOOD:2“") || strings.Contains(page.String(), "a tag would be lost") {
		t.Errorf("not named:\n%s", page.String())
	}
}
