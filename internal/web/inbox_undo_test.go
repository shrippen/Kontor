package web_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The row of a stored album leads to the question that takes it back, and that
// question back to the inbox, or on to the change; not while read-only, nor once it is taken back.
func TestInboxHeldUndo(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 2)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, sungLyrics{}.songs)
	// The same pages, never writing: what read_only shows. Setting up signs all
	// out, so both get the newer sign-in.
	still, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	keep(t, tokens, server, tokens[still])
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)

	if got := post(t, server, previewPath, url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d", got)
	}
	id := regexp.MustCompile(`name="change" value="(\d+)"`).FindStringSubmatch(pageHas(t, server, storeForm))[1]
	if got := post(t, server, storePath, url.Values{"folder": {"bootleg/Live"}, "change": {id}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("store: %d", got)
	}
	offList(t, server)

	held := "/eingang?halten=" + url.QueryEscape("deins@1@"+id+":bootleg/Live")
	undo := "/verlauf/" + id + "/zuruecknehmen"
	form := `<form method="post" action="` + undo + `"><input type="hidden" name="von" value="eingang">`
	until(t, func() bool { _, page := get(t, server, held, "de"); return strings.Contains(page, form) })
	holds(t, still, held, "Zum Album", "!"+undo)

	from := url.Values{"von": {"eingang"}}
	asked(t, server, undo, from).check(t, undo, "/eingang", "confirm=1&von=eingang")

	from.Set("confirm", "1")
	if got := sentTo(t, server, undo, from); got != "/verlauf/"+id {
		t.Errorf("after the yes: %q", got)
	}
	until(t, func() bool {
		c, err := repos.NewChanges(d).Get(1)
		return err == nil && c.State == model.StateUndone
	})
	holds(t, server, held, "!"+undo)
}

// sentTo is where a form leads on to.
func sentTo(t *testing.T, server *httptest.Server, path string, form url.Values) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.Header.Get("Location")
}
