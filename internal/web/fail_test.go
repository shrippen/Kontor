package web

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
)

// Each error of a service a page answers to gets its status and its own text,
// wrapped too.
func TestFail(t *testing.T) {
	answers := map[int]map[error]string{
		http.StatusNotFound: {
			fetch.ErrNoDownload: "there is no such download",
			fetch.ErrNoPlugin:   "there is no such plugin, or it cannot do this",
			watch.ErrNoRelease:  "this artist has no such release",
			library.ErrNoAlbum:  "no such album",
			library.ErrNoFolder: "no such folder",
			books.ErrNoLibrary:  "no such library",
			books.ErrNoBook:     "no such book",
			history.ErrNoChange: "no such change",
			waiting.ErrNoFolder: "no such folder in the inbox",
		},
		http.StatusBadRequest: {
			waiting.ErrDraft:   "not possible in an entry",
			books.ErrDraft:     "a field of the book is wrong",
			waiting.ErrAddress: "not the address of a release at Discogs",
			fetch.ErrEmpty:     "name an artist and a title, or an address",
			fetch.ErrAddress:   "need an address of http or https",
			fetch.ErrLong:      "this setting is too long",
			watch.ErrID:        "not a MusicBrainz ID",
			watch.ErrSince:     "the day must be given like 2026-12-23",
			watch.ErrChoice:    "no such choice for new releases",
			watch.ErrQuery:     "a search needs a name",
			library.ErrTagName: "not a name for a tag",
			inbox.ErrNoFolder:  "no such folder in auto, preview, prepare or bootleg",
			inbox.ErrNoRelease: "a release is needed",
			inbox.ErrBootleg:   "a bootleg takes no release, source or search",
			inbox.ErrNoLane:    "no such lane: auto, preview, prepare or bootleg",
			inbox.ErrSource:    "not the address of a web page (https://…)",
		},
		http.StatusConflict: {
			books.ErrReadOnly:    "storing is off",
			books.ErrNotNow:      "the book is being worked on",
			books.ErrNoPlan:      "not the newest preview of this book",
			books.ErrOffer:       "not the newest answer about this book",
			books.ErrProblem:     "this folder is not one book",
			waiting.ErrReadOnly:  "changing is off",
			waiting.ErrNoDraft:   "the files of this album were not read yet",
			waiting.ErrNoDiscogs: "asking Discogs needs a token",
			library.ErrNoSave:    "the rules in kontor.yaml cannot be changed from here",
			inbox.ErrReadOnly:    "storing is off",
			inbox.ErrFull:        "too many albums wait to be stored",
			inbox.ErrNoPlan:      "not the latest preview of this folder, or stored already",
			inbox.ErrNoShelve:    "this folder cannot be moved or deleted now",
			prepare.ErrNoThere:   "the library holds no album this folder could replace",
			prepare.ErrNested:    "the album to replace has another album in a subfolder",
			prepare.ErrInside:    "the new album would lie inside or around the one it replaces",
			inbox.ErrNoSplit:     "fewer than two albums to split the folder into",
			inbox.ErrMoved:       "the folder changed since it was searched",
			change.ErrOccupied:   "the target folder exists already",
			library.ErrReadOnly:  "changing is off",
			library.ErrStale:     "the album was changed since; open the form again",
			library.ErrNoEdit:    "there is no such preview",
			history.ErrReadOnly:  "changing is off",
			history.ErrNotNow:    "not possible with this change",
			jobs.ErrFull:         "the queue is full",
			fetch.ErrReadOnly:    "nothing is fetched while read_only is on",
			fetch.ErrBusy:        "this download is just going into the inbox",
			fetch.ErrNotNow:      "this download cannot do that now",
			fetch.ErrNoKey:       "set KONTOR_SECRET_KEY to a key made with \"openssl rand -base64 32\"",
			fetch.ErrNoHit:       "this hit is gone; search again",
		},
	}

	for status, texts := range answers {
		for err, text := range texts {
			answered(t, err, status, text)
			answered(t, fmt.Errorf("asked: %w", err), status, "asked: "+text)
		}
	}

	// An unknown error tells nothing of itself.
	answered(t, errors.New("open /secret: denied"), http.StatusInternalServerError, "Internal Server Error")
}

func answered(t *testing.T, err error, status int, text string) {
	t.Helper()
	out := httptest.NewRecorder()
	in := httptest.NewRequest(http.MethodGet, "/", nil)
	in.Header.Set("Accept-Language", "en")
	(&server{}).fail(out, in, err)

	// The page says the error in the owner's words and keeps its own.
	body, said := html.UnescapeString(out.Body.String()), plainErr(i18n.Lang("en"), err)
	if status == http.StatusInternalServerError {
		said = problemText{Said: "That did not work. The log of Kontor says why."}
		if strings.Contains(body, err.Error()) {
			t.Errorf("%v: a 500 tells of itself", err)
		}
	} else if !said.Known() || said.Original != "" && !strings.Contains(said.Original, text) {
		t.Errorf("%v: said %+v", err, said)
	}
	if out.Code != status || !strings.Contains(body, said.Said) || !strings.Contains(body, said.Original) {
		t.Errorf("%v: %d %q, want %d %q", err, out.Code, body, status, said.Said)
	}
}
