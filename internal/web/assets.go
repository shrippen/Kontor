package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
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

// packed are the style sheets and scripts, by name, about a quarter of their size.
// Fonts are packed already.
var packed = sync.OnceValue(func() map[string][]byte {
	out := map[string][]byte{}
	fs.WalkDir(static, "static", func(name string, _ fs.DirEntry, _ error) error {
		if ext := path.Ext(name); ext != ".css" && ext != ".js" {
			return nil
		}
		text, _ := static.ReadFile(name)
		var small bytes.Buffer
		w, _ := gzip.NewWriterLevel(&small, gzip.BestCompression)
		w.Write(text)
		w.Close()
		out["/"+name] = small.Bytes()
		return nil
	})
	return out
})

// assets serves the scripts, style sheets and fonts.
func assets() http.Handler {
	files, _ := fs.Sub(static, "static")
	serve := http.StripPrefix("/static/", http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") { // no lists of files
			http.NotFound(w, r)
			return
		}

		age := staticAge
		switch r.URL.Query().Get(versionKey) {
		case "":
		case build():
			age = foreverAge
		default:
			age = "no-cache" // a page of another version asks
		}
		w.Header().Set("Cache-Control", age)

		small, ok := packed()[r.URL.Path]
		if !ok {
			serve.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Vary", "Accept-Encoding")
		if !takesGzip(r) {
			serve.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(small))
	})
}

// takesGzip says whether the browser can read a packed answer: "gzip;q=0"
// refuses it.
func takesGzip(r *http.Request) bool {
	for _, one := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, weight, _ := strings.Cut(strings.TrimSpace(one), ";")
		if strings.TrimSpace(name) != "gzip" {
			continue
		}
		_, q, given := strings.Cut(weight, "q=")
		value, err := strconv.ParseFloat(strings.TrimSpace(q), 64)
		return !given || err != nil || value > 0
	}
	return false
}
