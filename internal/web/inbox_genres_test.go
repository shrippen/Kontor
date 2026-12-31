package web_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// genresAt holds who tells the genres to the planner of a database.
var genresAt = map[*sql.DB]prepare.Genres{}

// withGenres gives the planner of d its source of genres, if a test set one.
func withGenres(d *sql.DB, planner *prepare.Planner) *prepare.Planner {
	if genres := genresAt[d]; genres != nil {
		planner.UseGenres(genres)
	}
	return planner
}

// noGenres is a Last.fm that is busy.
type noGenres struct{}

func (noGenres) Album(context.Context, string, string) ([]string, error) {
	return nil, errors.New("last.fm album.gettoptags: too many requests")
}

func (noGenres) Artist(context.Context, string) ([]string, error) { return nil, nil }

// A preview made without genres as asking failed says so, and why; it is not
// one with a warning.
func TestInboxGenresMissing(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Fog", ".flac", 1)
	keep[*sql.DB, prepare.Genres](t, genresAt, d, noGenres{})
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, sungLyrics{}.songs, musicbrainz.New("http://127.0.0.1:1", "test"))
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)

	form := url.Values{"folder": {"bootleg/Fog"}}
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d, want 303", got)
	}
	body := pageHas(t, server, `action="/eingang/einlagern"`)
	_, english := get(t, server, "/eingang", "en")
	for page, want := range map[string]string{
		body:    "Ohne Genres von Last.fm: Der Dienst ist gerade überlastet.",
		english: "No genres from Last.fm: ",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("%q missing:\n%s", want, page)
		}
	}

	found, err := in.Results()
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || len(found[0].Warnings()) != 0 {
		t.Errorf("warnings: %+v", found)
	}
}
