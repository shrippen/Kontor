package web_test

import (
	"io"
	"net/http"
	"testing"
	"time"
)

// The page of the plugins renews itself by an answer that names no downloads.
func TestPluginPageRenewsInBrowser(t *testing.T) {
	demand(t)
	server := supplied(t)
	shows(t, server, "<strong>fake</strong>")
	send(t, server.URL, tokens[server], "/einstellungen/plugins/plugin/fake/anmelden", "", nil) // the page stays busy
	shows(t, server, "ABCD-EFGH")
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/einstellungen/plugins/stand" {
			inner.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"stamp":"other"}`)
	})
	requests := counted(server)

	b := signedIn(t, server, "/einstellungen/plugins")
	for range 100 {
		if requests.of("GET /einstellungen/plugins") > 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if requests.of("GET /einstellungen/plugins") < 2 {
		t.Error("a new stamp did not renew the page")
	}
	b.noErrors()
}
