package web_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// preps holds the planner of each inbox.
var preps = map[*inbox.Service]*prepare.Planner{}

// inboxOn is inbox.New that keeps the planner for preps.
func inboxOn(t *testing.T, prep *prepare.Planner, folders files.Folders, changes *change.Service, matches *repos.Matches, albums *repos.Albums, rules prepare.Rules, queue *jobs.Queue) *inbox.Service {
	in := inbox.New(prep, folders, changes, matches, albums, rules, queue)
	keep(t, preps, in, prep)
	return in
}

// frameAround is what a frame adds to the width of its picture, at most.
const frameAround = 40

type coverArchive struct{ data []byte }

func (a coverArchive) Front(context.Context, string, string) ([]byte, error) { return a.data, nil }

// The preview shows the cover of the archive from what is stored, or says
// that there is none (#265).
func TestInboxArchiveCover(t *testing.T) {
	image := testkit.Cover(t)
	for name, c := range map[string]struct {
		data []byte
		want []string
	}{
		"found": {image, []string{"Cover: Cover Art Archive", `src="/eingang/vorschau-cover?`}},
		"none":  {nil, []string{"Kein Cover: Das Cover Art Archive hat für diese Ausgabe keines"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := originOf(t, "preview/Ferry", ferry)
			preps[w.in].UseArchive(coverArchive{c.data}, nil)
			watching(t, w.in)
			form := url.Values{"folder": {w.folder}, "other": {ferryRelease}}
			if got := post(t, w.server, "/eingang/vorschau", form, "same-origin"); got != http.StatusSeeOther {
				t.Fatalf("preview: %d", got)
			}
			page := pageHas(t, w.server, storeForm)
			for _, want := range c.want {
				if !strings.Contains(page, want) {
					t.Errorf("no %q in\n%s", want, page)
				}
			}
			// The row shows the same picture, not an empty square (row: `is-row`).
			if row := strings.Contains(page, `cover-art is-row"><img src="/eingang/vorschau-cover?`); row != (c.data != nil) {
				t.Errorf("picture in the row: %v", row)
			}
			address := regexp.MustCompile(`src="(/eingang/vorschau-cover\?[^"]*)"`).FindStringSubmatch(page)
			if (address != nil) != (c.data != nil) {
				t.Fatalf("picture: %v", address)
			}
			if address == nil {
				return
			}
			code, picture := get(t, w.server, strings.ReplaceAll(address[1], "&amp;", "&"), "de")
			if code != http.StatusOK || picture != string(c.data) {
				t.Errorf("picture: %d, %d bytes", code, len(picture))
			}
		})
	}
}

// In the preview the frame of the cover is as wide as the picture, and no list
// has its bullets left of the card.
func TestInboxPreviewLook(t *testing.T) {
	demand(t)
	w := originOf(t, "preview/Ferry", ferry)
	preps[w.in].UseArchive(coverArchive{testkit.Cover(t)}, nil)
	watching(t, w.in)
	post(t, w.server, "/eingang/vorschau", url.Values{"folder": {w.folder}, "other": {ferryRelease}}, "same-origin")
	pageHas(t, w.server, storeForm)
	b := signedIn(t, w.server, "/eingang")

	for _, width := range []int{1280, 390} {
		b.window(width, 800)
		b.eval(`document.querySelectorAll("[data-row] details").forEach((d) => d.open = true)`)
		b.wait(`document.querySelector("figure.entry-option img")?.complete`)
		// The frame has a padding and a border around the picture.
		if got := b.eval(`document.querySelector("figure.entry-option").offsetWidth - document.querySelector("figure.entry-option img").offsetWidth`).(float64); got > frameAround {
			t.Errorf("%d: the frame is %v wider than the picture", width, got)
		}
		if got := b.eval(`[...document.querySelectorAll("[data-row] li")].filter((li) => getComputedStyle(li).listStyleType !== "none" && parseFloat(getComputedStyle(li.parentElement).paddingLeft) < 16).length`); got != 0.0 {
			t.Errorf("%d: %v bullets hang out", width, got)
		}
	}
	b.noErrors()
}
