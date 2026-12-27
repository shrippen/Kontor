package web

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"sync"
)

// While something plays, player.js fetches the pages itself and swaps their
// content, so that the sound goes on.
const (
	// swapHeader marks a request of player.js.
	swapHeader = "X-Kontor-Swap"
	// movedHeader names where a redirect of such a request leads. fetch would
	// follow it by itself and drop the "#..." of the address.
	movedHeader = "X-Kontor-Moved"
)

// swappable turns a redirect of player.js into an empty answer that names the
// address, which the script then fetches.
func swappable(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(swapHeader) != "" {
			w = &redirected{ResponseWriter: w}
		}
		next.ServeHTTP(w, r)
	})
}

// redirected drops the body of a redirect and sends it as 200 with movedHeader.
type redirected struct {
	http.ResponseWriter
	dropped bool
}

func (m *redirected) WriteHeader(status int) {
	to := m.Header().Get("Location")
	if status < http.StatusMovedPermanently || status > http.StatusSeeOther || to == "" {
		m.ResponseWriter.WriteHeader(status)
		return
	}
	m.dropped = true
	m.Header().Del("Location")
	m.Header().Set(movedHeader, to)
	m.ResponseWriter.WriteHeader(http.StatusOK)
}

func (m *redirected) Write(p []byte) (int, error) {
	if m.dropped {
		return len(p), nil
	}
	return m.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the connection.
func (m *redirected) Unwrap() http.ResponseWriter { return m.ResponseWriter }

// build names this version of the pages: player.js swaps in only pages of the
// same one, as their scripts and markup belong together.
var build = sync.OnceValue(func() string {
	sum := sha256.New()
	for _, files := range []fs.FS{templateFiles, static} {
		_ = fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := fs.ReadFile(files, path)
			sum.Write(data)
			return err
		})
	}
	return hex.EncodeToString(sum.Sum(nil))[:16]
})
