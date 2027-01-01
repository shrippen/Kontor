package web

import (
	_ "embed"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// The HTTP API (A-13), described in openapi.yaml. It reads what the pages show
// through the same services, and starts a scan and a search. With a token that
// may write it also stores a preview, takes a change back, watches an artist and
// hides a suggestion (apichange.go). It knows a token alone, no cookie:
//
//	Authorization: Bearer kontor_…
const (
	apiPrefix = "/api/"
	apiRoot   = apiPrefix + "v1"
	bearer    = "Bearer "
)

// The pages of a list.
const (
	apiPageSize = 50
	apiPageMost = 200
)

//go:embed openapi.yaml
var apiDescription []byte

// Runs are what the API tells of what goes on in the background, and can start.
type Runs struct {
	Rescan func()        // has the libraries read again; it waits for nothing
	Queues []*jobs.Queue // of what was asked for
}

type apiRoute struct {
	method, path string
	handle       http.HandlerFunc
	needs        model.TokenRight
}

// apiRoutes are all there is below apiRoot.
func (s *server) apiRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, apiRoot + "/openapi.yaml", s.apiOpenAPI, model.TokenReads},
		{http.MethodGet, apiRoot + "/albums", s.apiAlbums, model.TokenReads},
		{http.MethodGet, apiRoot + "/albums/{folder...}", s.apiAlbum, model.TokenReads},
		{http.MethodGet, apiRoot + "/inbox", s.apiInbox, model.TokenReads},
		{http.MethodPost, apiRoot + "/inbox/search", s.apiSearch, model.TokenReads},
		{http.MethodGet, apiRoot + "/history", s.apiHistory, model.TokenReads},
		{http.MethodGet, apiRoot + "/jobs", s.apiJobs, model.TokenReads},
		{http.MethodGet, apiRoot + "/news", s.apiNews, model.TokenReads},
		{http.MethodGet, apiRoot + "/discover", s.apiDiscover, model.TokenReads},
		{http.MethodGet, apiRoot + "/discover/artists", s.apiSimilar, model.TokenReads},
		{http.MethodGet, apiRoot + "/discover/albums", s.apiMissing, model.TokenReads},
		{http.MethodGet, apiRoot + "/concerts", s.apiConcerts, model.TokenReads},
		{http.MethodPost, apiRoot + "/scan", s.apiScan, model.TokenReads},
		{http.MethodGet, apiRoot + "/books", s.apiBooks, model.TokenReads},
		{http.MethodGet, apiRoot + "/books/{library}/{folder...}", s.apiBook, model.TokenReads},
		{http.MethodGet, apiRoot + "/health", s.apiHealth, model.TokenReads},
		{http.MethodGet, apiRoot + "/inbox/previews/{id}", s.apiPreview, model.TokenReads},
		{http.MethodPost, apiRoot + "/inbox/previews/{id}/confirm", s.apiConfirm, model.TokenWrites},
		{http.MethodPost, apiRoot + "/history/{id}/undo", s.apiUndo, model.TokenWrites},
		{http.MethodPost, apiRoot + "/watched", s.apiWatch, model.TokenWrites},
		{http.MethodPost, apiRoot + "/discover/hidden", s.apiHide, model.TokenWrites},
	}
}

// apiFor are the routes for tokens with a right. What it does not cover is
// refused.
func (s *server) apiFor(may model.TokenRight) http.Handler {
	mux := http.NewServeMux()
	for _, route := range s.apiRoutes() {
		handle := route.handle
		if route.needs == model.TokenWrites && may != model.TokenWrites {
			handle = func(w http.ResponseWriter, _ *http.Request) {
				apiError(w, http.StatusForbidden, "this token may only read")
			}
		}
		mux.HandleFunc(route.method+" "+route.path, handle)
		// The same path with another method.
		mux.HandleFunc(route.path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", route.method)
			apiError(w, http.StatusMethodNotAllowed, "method not allowed")
		})
	}
	mux.HandleFunc(apiPrefix, func(w http.ResponseWriter, _ *http.Request) {
		apiError(w, http.StatusNotFound, "no such address")
	})
	return mux
}

// api serves the routes to who shows a token; all answers are JSON.
func (s *server) api() http.Handler {
	routes := map[model.TokenRight]http.Handler{model.TokenReads: s.apiFor(model.TokenReads), model.TokenWrites: s.apiFor(model.TokenWrites)}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), bearer)
		may, err := s.Auth.TokenMay(secret)
		if err != nil {
			apiFail(w, err)
			return
		}
		serve, ok := routes[may]
		if !ok && secret != "" && !s.Auth.MayMiss(s.sender(r)) {
			apiError(w, http.StatusTooManyRequests, "too many wrong tokens; try again later")
			return
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			apiError(w, http.StatusUnauthorized, "a valid token is needed: Authorization: Bearer <token>")
			return
		}
		serve.ServeHTTP(w, r)
	})
}

// apiAnswer answers v as JSON, never from a cache: to the API and to the scripts
// of the pages.
func apiAnswer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("answer as JSON", "err", err)
	}
}

func apiError(w http.ResponseWriter, status int, why string) {
	apiAnswer(w, status, struct {
		Error string `json:"error"`
	}{why})
}

// apiFail is fail as JSON.
func apiFail(w http.ResponseWriter, err error) {
	if status, ok := statusOf[model.KindOf(err)]; ok {
		apiError(w, status, err.Error())
		return
	}
	slog.Error("api", "err", err)
	apiError(w, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError))
}

// apiList is one page of a list. Total is left out where it is not counted.
type apiList struct {
	Items   any  `json:"items"`
	Page    int  `json:"page"`
	PerPage int  `json:"per_page,omitempty"` // left out for the history
	Total   *int `json:"total,omitempty"`
	More    bool `json:"more"`
}

// paging reads ?page= and ?per_page=; it answers a wrong one itself.
func paging(w http.ResponseWriter, r *http.Request) (page, size int, ok bool) {
	page, size = 1, apiPageSize
	for _, field := range []struct {
		name string
		into *int
		most int
	}{{"page", &page, 1 << 30}, {"per_page", &size, apiPageMost}} {
		text := r.URL.Query().Get(field.name)
		if text == "" {
			continue
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > field.most {
			apiError(w, http.StatusBadRequest, field.name+": a number from 1 to "+strconv.Itoa(field.most))
			return 0, 0, false
		}
		*field.into = n
	}
	return page, size, true
}

// apiPage answers with the page of all that was asked for.
func apiPage[T any](w http.ResponseWriter, r *http.Request, all []T) {
	if list, ok := pageOf(w, r, all); ok {
		apiAnswer(w, http.StatusOK, list)
	}
}

// pageOf cuts the page asked for out of all; it answers a wrong one itself.
func pageOf[T any](w http.ResponseWriter, r *http.Request, all []T) (apiList, bool) {
	page, size, ok := paging(w, r)
	if !ok {
		return apiList{}, false
	}
	from := len(all)
	if page-1 <= len(all)/size {
		from = min((page-1)*size, len(all))
	}
	to := min(from+size, len(all))
	items := append([]T{}, all[from:to]...) // [] rather than null
	total := len(all)
	return apiList{Items: items, Page: page, PerPage: size, Total: &total, More: to < total}, true
}

func (s *server) apiOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.Write(apiDescription)
}
