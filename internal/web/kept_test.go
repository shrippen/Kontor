package web

import (
	"bytes"
	"html"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
)

// A file that keeps its ending is said so before the import and after a
// refusal, in place of "correct it first" (#288).
func TestInboxNamesKept(t *testing.T) {
	r := inbox.Result{Found: model.Found{Folder: "auto/Fog", Problem: model.FolderProblem{Kind: model.ProblemEnding, File: "01.mp3", Text: "mp4+hidden"},
		Misnamed: []model.Misnamed{{File: "01.mp3", Format: model.FormatMP4.Hide()}, {File: "02.flac", Format: model.FormatDSF}}}}
	var page bytes.Buffer
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
		t.Fatal(err)
	}
	got := html.UnescapeString(page.String())
	for _, want := range []string{"01.mp3 heißt .mp3, enthält aber MP4, und mit der richtigen Endung gingen Tags verloren",
		"02.flac heißt .flac, enthält aber DSF, und Kontor liest diese Endung nicht"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "keeps its ending") {
		t.Error("the stored problem shows")
	}

	en := editError(i18n.Lang("en"), &change.KeptError{File: "01.mp3", Format: model.FormatMP4.Hide()})
	if !strings.Contains(en, "01.mp3 is named .mp3 but holds MP4") {
		t.Errorf("en: %s", en)
	}
}

// An import planned before the endings were told is said to be out of date.
func TestInboxNamesStale(t *testing.T) {
	r := inbox.Result{Found: model.Found{Folder: "auto/Fog", Problem: model.FolderProblem{Kind: model.ProblemOutdated, File: "01.mp3"}}}
	var page bytes.Buffer
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
		t.Fatal(err)
	}
	got := html.UnescapeString(page.String())
	if !strings.Contains(got, "01.mp3: Die Vorschau ist veraltet") || strings.Contains(got, "out of date") {
		t.Errorf("not said:\n%s", got)
	}
}
