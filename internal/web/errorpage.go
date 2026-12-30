package web

import (
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"kontor/internal/i18n"
	"kontor/internal/model"
)

// errNoPage is what an address that leads nowhere is refused with.
var errNoPage = errors.New("404 page not found")

// errorView is what the page of a refused request says.
type errorView struct {
	Lang    i18n.Lang
	Status  int
	Problem problemText
}

// errorPageFrame stands alone, without menu or numbers: it must show even if
// those are what failed.
var errorPageFrame = sync.OnceValue(func() *template.Template {
	return template.Must(template.New("fehler.html").Funcs(funcs).ParseFS(versionedFS{templateFiles}, "templates/layout.html", "templates/parts.html", "templates/fehler.html"))
})

// fail answers with the status of the error's kind; one without a kind is a
// 500 that tells nothing of itself but in the log.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if status, ok := statusOf[model.KindOf(err)]; ok {
		refuse(w, r, status, err)
		return
	}
	slog.Error("page", "err", err)
	lang := langOf(r)
	errorPage(w, errorView{lang, http.StatusInternalServerError, problemText{Said: i18n.T(lang, "error.hidden")}})
}

// refuse answers with a page that says err.
func refuse(w http.ResponseWriter, r *http.Request, status int, err error) {
	lang := langOf(r)
	errorPage(w, errorView{lang, status, plainErr(lang, err)})
}

func notFound(w http.ResponseWriter, r *http.Request) {
	refuse(w, r, http.StatusNotFound, errNoPage)
}

func langOf(r *http.Request) i18n.Lang { return i18n.Pick(r.Header.Get("Accept-Language")) }

func errorPage(w http.ResponseWriter, v errorView) {
	var out strings.Builder
	if err := errorPageFrame().Execute(&out, v); err != nil {
		slog.Error("error page", "err", err)
		http.Error(w, http.StatusText(v.Status), v.Status)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(v.Status)
	io.WriteString(w, out.String())
}
