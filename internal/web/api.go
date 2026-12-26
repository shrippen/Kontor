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
// through the same services, and starts two things: a scan and a search. It
// knows a token alone, no cookie:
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
}

// apiRoutes are all there is below apiRoot.
func (s *server) apiRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, apiRoot + "/openapi.yaml", s.apiOpenAPI},
		{http.MethodGet, apiRoot + "/albums", s.apiAlbums},
		{http.MethodGet, apiRoot + "/albums/{folder...}", s.apiAlbum},
		{http.MethodGet, apiRoot + "/inbox", s.apiInbox},
		{http.MethodPost, apiRoot + "/inbox/search", s.apiSearch},
		{http.MethodGet, apiRoot + "/history", s.apiHistory},
		{http.MethodGet, apiRoot + "/jobs", s.apiJobs},
		{http.MethodGet, apiRoot + "/news", s.apiNews},
		{http.MethodPost, apiRoot + "/scan", s.apiScan},
	}
}

// api serves the routes to who shows a token; all answers are JSON.
func (s *server) api() http.Handler {
	mux := http.NewServeMux()
	for _, route := range s.apiRoutes() {
		mux.HandleFunc(route.method+" "+route.path, route.handle)
		// The same path with another method.
		mux.HandleFunc(route.path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", route.method)
			apiError(w, http.StatusMethodNotAllowed, "method not allowed")
		})
	}
	mux.HandleFunc(apiPrefix, func(w http.ResponseWriter, _ *http.Request) {
		apiError(w, http.StatusNotFound, "no such address")
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), bearer)
		ok, err := s.auth.ValidToken(secret)
		if err != nil {
			apiFail(w, err)
			return
		}
		if !ok && secret != "" && !s.auth.MayMiss(s.sender(r)) {
			apiError(w, http.StatusTooManyRequests, "too many wrong tokens; try again later")
			return
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			apiError(w, http.StatusUnauthorized, "a valid token is needed: Authorization: Bearer <token>")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func apiAnswer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("answer of the api", "err", err)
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
	page, size, ok := paging(w, r)
	if !ok {
		return
	}
	from := len(all)
	if page-1 <= len(all)/size {
		from = min((page-1)*size, len(all))
	}
	to := min(from+size, len(all))
	items := append([]T{}, all[from:to]...) // [] rather than null
	total := len(all)
	apiAnswer(w, http.StatusOK, apiList{Items: items, Page: page, PerPage: size, Total: &total, More: to < total})
}

func (s *server) apiOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.Write(apiDescription)
}
