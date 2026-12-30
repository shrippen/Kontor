package web_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// stateIs fails unless path answers as the state of a run: JSON that is not
// kept, with this body.
func stateIs(t *testing.T, server *httptest.Server, path, want string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%s: %d %q %q", path, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Cache-Control"))
	}
	if !strings.HasPrefix(string(body), want) || !strings.HasSuffix(string(body), "}\n") {
		t.Errorf("%s: %s", path, body)
	}
}

// Each progress bar gets the same kind of answer (A-06).
func TestRunStates(t *testing.T) {
	const idle = `{"running":false,"read":0,"total":0,"err":""`

	_, books := bookSite(t)
	stateIs(t, books, "/eingang/hoerbuch/stand?folder="+url.QueryEscape(fogArrival), idle+"}")
	stateIs(t, books, "/hoerbuecher/Novels%20&%20Plays/wartung/stand", idle+"}")
	stateIs(t, books, "/stand", `{"running":false,`)

	loud, _ := loudSite(t)
	stateIs(t, loud, "/wartung/lautheit/stand", idle+"}")

	backup := fogSite(t, waitingDecoder{})
	for _, query := range []string{"", "?lauf"} {
		stateIs(t, backup.server, originalsPage+"/stand"+query, idle+"}")
	}
	stateIs(t, backup.server, originalsPage+"/stand?pruefen", idle+"}")
}

// An upload over the limit of a picture leads back to its page, which says why.
func TestUploadTooLarge(t *testing.T) {
	const tooLarge = 21 << 20

	server, _, write := pictureSite(t, &services{}, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann", "Fog", "1.flac"), model.Tags{"TITLE": {"One"}}, nil)
	})
	write()
	if code, at := upload(t, server, "/albumcover-hochladen/Ann/Fog", make([]byte, tooLarge)); code != http.StatusSeeOther || at != coverAt+"?fehler=bild" {
		t.Errorf("album: %d %s", code, at)
	}

	books, _, begin, _ := fixing(t, map[string]string{"Ann/Fog": "Old."})
	begin()
	form := bookFormOf(says(t, books, editFog))
	if code, at := sendBookEdit(t, books.URL, tokens[books], form, make([]byte, tooLarge)); code != http.StatusSeeOther || at != editFog+"?grund=bild" {
		t.Errorf("book: %d %s", code, at)
	}
}

// Taking something off a maintenance list, or bringing it back, shows that list
// again.
func TestHideRedirects(t *testing.T) {
	server := site(t)
	for path, want := range map[string]string{
		"/wartung/umgewandelt/ausblenden": "/wartung?art=fake#liste",
		"/wartung/umgewandelt/einblenden": "/wartung?art=fake#liste",
		"/wartung/klang/ausblenden":       "/wartung?art=sound#liste",
		"/wartung/klang/einblenden":       "/wartung?art=sound#liste",
		"/wartung/qualitaet/ausblenden":   "/wartung/qualitaet#liste",
		"/wartung/qualitaet/einblenden":   "/wartung/qualitaet#liste",
		"/wartung/doppelte/ausblenden":    "/wartung/doppelte",
		"/wartung/doppelte/einblenden":    "/wartung/doppelte?ausgeblendet=1",
	} {
		form := url.Values{"folder": {"Ann/Fog"}, "gruppe": {"key"}}
		if code, at := postLocation(t, server, path, form); code != http.StatusSeeOther || at != want {
			t.Errorf("%s: %d %s", path, code, at)
		}
	}
}
