package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const ferryRelease = "11111111-2222-3333-4444-555555555555"

// The page to assign by hand reads in the background, shows number and length
// of both sides, keeps a refused choice and queues the preview (E-08).
func TestPairingPage(t *testing.T) {
	data, err := os.ReadFile("../wrkit/testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/release/"+ferryRelease:
			_, _ = w.Write(data)
			return
		case strings.HasPrefix(r.URL.Path, "/release/"):
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	for _, name := range []string{"one", "two"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], "preview/Bare", name+".flac"), model.Tags{"COMMENT": {name}})
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, nil, testkit.Unpaced(musicbrainz.New(mb.URL, "test")))
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)

	const page = "/eingang/zuordnen?folder=preview%2FBare"
	unreadRelease(t, server, page)
	form := url.Values{"folder": {"preview/Bare"}, "other": {ferryRelease}}
	if got := post(t, server, "/eingang/zuordnen", form, "cross-site"); got != http.StatusForbidden {
		t.Errorf("from another site: %d, want 403", got)
	}
	if got := post(t, server, "/eingang/zuordnen", form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("read: %d, want 303", got)
	}
	var body string
	for deadline := time.Now().Add(pageWait); !strings.Contains(body, `name="t1"`); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not read:\n%s", body)
		}
		_, body = get(t, server, page, "de")
	}
	for _, want := range []string{"Bitte wählen", "gehört nicht dazu", "1.1 · 0:01 · Harbour", "1.2 · 0:01 · Open Sea", "one.flac", "· 0:01"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}

	send := func(first, second string) (int, string) {
		choice := url.Values{"folder": {"preview/Bare"}, "release": {ferryRelease}, "t0": {first}, "t1": {second}}
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/eingang/zuordnen/vorschau", strings.NewReader(choice.Encode()))
		return answer(t, server, req)
	}
	refusals(t, send)

	if status, _ := send("1", "0"); status != http.StatusOK { // followed to the inbox
		t.Fatalf("choice: %d", status)
	}
	pageHas(t, server, storeForm)
	if body := pageHas(t, server, "Deine Zuordnung ansehen"); !strings.Contains(body, `formaction="/eingang/zuordnen"`) {
		t.Error("no button to assign")
	}

	keptPairing(t, server, page)
}

// refusals sends choices that do not hold: each is said and shown as sent.
func refusals(t *testing.T, send func(first, second string) (int, string)) {
	t.Helper()
	for why, choice := range map[string][2]string{
		"Ein Titel ist zweimal gewählt.": {"0", "0"},
		"Sag für jede Datei":             {"0", ""},
		"Keine Datei gehört dazu.":       {"-1", "-1"},
	} {
		if status, body := send(choice[0], choice[1]); status != http.StatusBadRequest || !strings.Contains(body, why) {
			t.Errorf("%v: %d, want 400 with %q:\n%s", choice, status, why, body)
		} else if got := chosenOf(body); got != choice {
			t.Errorf("%q: shows %v, want the refused %v", why, got, choice)
		}
	}
}

// chosenOf is what the two selects of the page show, "" for nothing.
func chosenOf(body string) (out [2]string) {
	for i := range out {
		_, rest, _ := strings.Cut(body, fmt.Sprintf(`name="t%d">`, i))
		options, _, _ := strings.Cut(rest, "</select>")
		if found := selectedOption.FindStringSubmatch(options); found != nil {
			out[i] = found[1]
		}
	}
	return out
}

var selectedOption = regexp.MustCompile(`value="([^"]*)" selected`)

// keptPairing reads for another release: the saved assignment stays, and the
// page says so.
func keptPairing(t *testing.T, server *httptest.Server, page string) {
	t.Helper()
	unreadRelease(t, server, page)
	_, body := get(t, server, page, "de")
	for _, want := range []string{"Deine gespeicherte Zuordnung gilt", "Zuordnung verwerfen"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
}

// answer sends a form of the signed-in owner and returns the page it ends at.
func answer(t *testing.T, server *httptest.Server, req *http.Request) (int, string) {
	t.Helper()
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Language", "de")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// A release that cannot be read is told in the owner's language.
func unreadRelease(t *testing.T, server *httptest.Server, page string) {
	t.Helper()
	form := url.Values{"folder": {"preview/Bare"}, "other": {"99999999-2222-3333-4444-555555555555"}}
	if got := post(t, server, "/eingang/zuordnen", form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("read: %d, want 303", got)
	}
	for lang, want := range map[string]string{"de": "unter dieser Nummer oder Adresse keine Ausgabe", "en": "no release with tracks under this number or address"} {
		var body string
		for deadline := time.Now().Add(pageWait); !strings.Contains(body, want); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%q missing:\n%s", want, body)
			}
			_, body = get(t, server, page, lang)
		}
	}
}
