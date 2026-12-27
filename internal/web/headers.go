package web

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"kontor/internal/services/waiting"
)

// policy is the Content-Security-Policy of every answer: nothing but what
// the pages use.
//
//   - script-src: the files of static/ and the inline scripts of the
//     templates, by their hash
//   - style-src-attr: the pages set colours and widths in style="..."
//   - media-src: the tracks listened to
//   - img-src data: the drawings in Kante's style sheet
//   - form-action: Kontor and MusicBrainz' release editor
const policy = "default-src 'none'; script-src 'self' %s; style-src 'self'; style-src-attr 'unsafe-inline'; " +
	"img-src 'self' data:; media-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self' %s; base-uri 'none'; frame-ancestors 'none'"

// inline finds a script written into a template, not one loaded from a file.
var inline = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// guarded tells the browser what an answer may do: load only from Kontor,
// stay out of frames, keep its type, and name pages only to Kontor itself.
func guarded(next http.Handler) http.Handler {
	csp := fmt.Sprintf(policy, strings.Join(hashes(templateFiles), " "), originOf(waiting.FormURL))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// hashes names each inline script of the templates as a policy does, e.g.
// 'sha256-47DEQpj8...'. The templates are part of the program, so a changed
// script brings its own hash. The hash is of the template's text, so the
// script must go out unchanged: html/template drops comments in it and fills
// in {{...}}. The tests fail on a page whose script is not covered.
func hashes(templates fs.FS) []string {
	var out []string
	names, _ := fs.Glob(templates, "templates/*.html")
	for _, name := range names {
		text, _ := fs.ReadFile(templates, name)
		for _, script := range inline.FindAllSubmatch(text, -1) {
			sum := sha256.Sum256(script[1])
			out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		}
	}
	return out
}

// originOf is the scheme and host of an address of the program.
func originOf(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		panic(err)
	}
	return parsed.Scheme + "://" + parsed.Host
}
