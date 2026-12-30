package web

import (
	"embed"
	"io/fs"
	"net/http"
	"regexp"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var static embed.FS

const (
	versionKey = "v" // of an address below /static/: the build it is of

	// foreverAge is for an address that names its version: another version has
	// another address.
	foreverAge = "public, max-age=31536000, immutable"
	// staticAge is for one that does not: the fonts, named by the style sheets.
	staticAge = "public, max-age=86400"
)

var assetAddress = regexp.MustCompile(`="(/static/[^"?]+)"`)

// versionedFS are the templates, with the build in each address of a script or
// style sheet. Else a browser would mix those of two versions after an update.
//
//	src="/static/live.js"  ─►  src="/static/live.js?v=1f0c…"
type versionedFS struct{ embed.FS }

func (f versionedFS) ReadFile(name string) ([]byte, error) {
	text, err := f.FS.ReadFile(name)
	return assetAddress.ReplaceAll(text, []byte(`="$1?`+versionKey+`=`+build()+`"`)), err
}

// assets serves the scripts, style sheets and fonts.
func assets() http.Handler {
	files, _ := fs.Sub(static, "static")
	serve := http.StripPrefix("/static/", http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		age := staticAge
		switch r.URL.Query().Get(versionKey) {
		case "":
		case build():
			age = foreverAge
		default:
			age = "no-cache" // a page of another version asks
		}
		w.Header().Set("Cache-Control", age)
		serve.ServeHTTP(w, r)
	})
}
