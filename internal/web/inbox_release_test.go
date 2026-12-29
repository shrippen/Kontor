package web_test

import (
	"regexp"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// A preview that has no report kept still knows its release from its tags.
func TestInboxPreviewNoReport(t *testing.T) {
	server, in, d, _ := replaceWorld(t)
	watching(t, in)
	c := replacing()
	c.Report = nil
	c.Steps = []model.Step{copied("preview/Sea", "03.flac", nil, model.Tags{model.TagReleaseID: {replaceRelease}, model.TagAlbum: {"Sea"}})}
	planPreview(t, d, c)

	_, page := get(t, server, "/eingang", "de")
	if form, sent := again(t, page, "preview/Sea"); sent.Get("release") != replaceRelease {
		t.Errorf("sends release=%q:\n%s", sent.Get("release"), form)
	}
}

// secondShown is replaceWorld with two releases found, of which a preview
// shows the second; its files carry that number already.
func secondShown(t *testing.T) (page string) {
	t.Helper()
	server, in, d, _ := replaceWorld(t)
	other := model.Candidate{ReleaseID: replaceFresh, Title: "Sea", Artist: "Bo", Match: 60}
	found := model.Found{Folder: "preview/Sea", Existing: replaceHome, Candidates: []model.Candidate{{ReleaseID: replaceRelease, Title: "Sea", Artist: "Bo", Match: 97.5}, other}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	c := replacing()
	c.Replaces, c.Report = "", took(replaceFresh)
	planPreview(t, d, c)
	_, page = get(t, server, "/eingang", "de")
	return page
}

// What the row offers for the album there is the release the preview shows.
func TestInboxReplaceShown(t *testing.T) {
	row := rowOf(t, secondShown(t), "preview/Sea")
	offers := 0
	for _, form := range strings.Split(row, "</form>") {
		if !strings.Contains(form, `name="replace"`) {
			continue
		}
		offers++
		if sent := regexp.MustCompile(`name="release" value="([^"]*)"`).FindStringSubmatch(form); sent == nil || sent[1] != replaceFresh {
			t.Errorf("offers to replace as %v, shown is %s:\n%s", sent, replaceFresh, form)
		}
	}
	if offers == 0 {
		t.Fatalf("nothing offered for the album there:\n%s", row)
	}
}

// Enter previews what was chosen in the list, by mouse or arrows.
func TestKeyEnterAfterListChoice(t *testing.T) {
	demand(t)
	server, in, d, _ := replaceWorld(t)
	other := model.Candidate{ReleaseID: replaceFresh, Title: "Sea", Artist: "Bo", Match: 60}
	found := model.Found{Folder: "preview/Sea", Existing: replaceHome, Candidates: []model.Candidate{{ReleaseID: replaceRelease, Title: "Sea", Artist: "Bo", Match: 97.5}, other}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	planPreview(t, d, replacing())
	b := signedIn(t, server, "/eingang")
	const row = `document.querySelector('[data-row="preview/Sea"]')`
	b.wait(`document.readyState === "complete" && ` + row + `?.querySelector('input[name=replace]')`)
	b.eval(`window.addEventListener("submit", (e) => { window.sent = new URLSearchParams(new FormData(e.target)).toString(); e.preventDefault(); e.stopImmediatePropagation(); }, true)`)

	// What the browser does for a choice in the list.
	b.eval(row + `.querySelector("details.actions").open = true; { const list = ` + row + `.querySelector("select[name=release]"); list.value = "` + replaceFresh + `"; list.dispatchEvent(new Event("change", { bubbles: true })) }`)
	b.eval(row + `.focus()`)
	b.key("Enter", 13, false)
	sent, _ := b.eval(`window.sent`).(string)
	if !strings.Contains(sent, "release="+replaceFresh) || strings.Contains(sent, "replace=") {
		t.Errorf("Enter sends %q", sent)
	}
	b.noErrors()
}
