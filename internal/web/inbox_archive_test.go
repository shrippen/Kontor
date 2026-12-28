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
