package web

import (
	"errors"
	"net/http"
	"slices"
	"strings"
)

// What the mux and the guard against foreign pages refuse never reaches a
// handler; here it gets the page of a refusal too.

// errNoMethod is what a method an address does not take is refused with.
var errNoMethod = errors.New(http.StatusText(http.StatusMethodNotAllowed))

// plainPaths hold scripts, styles and sound: a refusal there is shown by no
// one and stays plain text.
var plainPaths = []string{"/static/", "/ton/"}

func keepsPlain(path string) bool {
	return slices.ContainsFunc(plainPaths, func(prefix string) bool { return strings.HasPrefix(path, prefix) })
}

// foreignGuard refuses what a page of another site sends. The API answers in
// JSON.
func foreignGuard(next http.Handler) http.Handler {
	guard := http.NewCrossOriginProtection()
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		why := guard.Check(r)
		switch {
		case strings.HasPrefix(r.URL.Path, apiPrefix):
			apiError(w, http.StatusForbidden, why.Error())
		case keepsPlain(r.URL.Path):
			http.Error(w, why.Error(), http.StatusForbidden)
		default:
			refuse(w, r, http.StatusForbidden, why)
		}
	}))
	return guard.Handler(next)
}

// pagedRefusals serves mux; its own 404 and 405 become pages. Its redirects
// stay as they are.
func pagedRefusals(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		own, pattern := mux.Handler(r)
		if pattern != "" || keepsPlain(r.URL.Path) {
			mux.ServeHTTP(w, r)
			return
		}

		got := &unsent{header: http.Header{}}
		own.ServeHTTP(got, r)
		switch got.status {
		case http.StatusNotFound:
			notFound(w, r)
		case http.StatusMethodNotAllowed:
			w.Header().Set("Allow", got.header.Get("Allow"))
			refuse(w, r, got.status, errNoMethod)
		default:
			mux.ServeHTTP(w, r)
		}
	})
}

// unsent takes the status and headers of an answer that is not sent.
type unsent struct {
	header http.Header
	status int
}

func (u *unsent) Header() http.Header         { return u.header }
func (u *unsent) Write(p []byte) (int, error) { return len(p), nil }
func (u *unsent) WriteHeader(status int)      { u.status = status }
