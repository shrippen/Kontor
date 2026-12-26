package web

import (
	"io"
	"net/http"
	"strings"
	"time"
)

// bodyTimeout is how long the body of a request may take to arrive; 8 MB of
// tags, the largest form, need 1.1 Mbit/s. Of an upload of music, which takes
// hours, or of a picture it is how long one read may take.
const bodyTimeout = time.Minute

// limitBody cuts off a request whose body does not arrive, so that it does
// not hold its connection for ever. Once a body is read, the server lifts the
// deadline itself: the answer may take as long as it takes, and the next
// request on the connection starts without it.
func limitBody(next http.Handler, wait time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Without a body the server reads on already, to see the browser
		// leave: a deadline would cancel the request.
		if r.ContentLength == 0 {
			next.ServeHTTP(w, r)
			return
		}

		// Set ahead of the pages: what they leave unread, the server reads.
		conn := http.NewResponseController(w)
		renew := func() {
			// The server's own writers can all do this; a test's recorder
			// has no connection to guard.
			_ = conn.SetReadDeadline(time.Now().Add(wait))
		}
		renew()
		if isUpload(r.URL.Path) {
			r.Body = &renewed{ReadCloser: r.Body, renew: renew}
		}
		next.ServeHTTP(w, r)
	})
}

// isUpload says whether the address takes files.
func isUpload(path string) bool {
	portrait := strings.HasPrefix(path, portraitPath+"/") && strings.HasSuffix(path, "/"+uploadAction)
	return path == uploadPath || strings.HasPrefix(path, coverPagePath+"-"+uploadAction+"/") || portrait
}

// renewed is a body whose deadline starts anew before every read, so the
// time between two reads, e.g. writing to a disk, does not count.
type renewed struct {
	io.ReadCloser
	renew func()
	over  bool // no deadline any more: the server has lifted it
}

func (b *renewed) Read(p []byte) (int, error) {
	if !b.over {
		b.renew()
	}
	n, err := b.ReadCloser.Read(p)
	b.over = b.over || err != nil
	return n, err
}
