package lyrics

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
)

// served asks the sources of a run of a server and tells what came back.
func served(t *testing.T, source model.LyricSource, answer http.HandlerFunc) (got []model.Lyric, down []model.LyricSource, kept memory) {
	t.Helper()
	srv := httptest.NewServer(answer)
	t.Cleanup(srv.Close)
	to, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := New(&http.Client{Transport: redirect{to}})
	for _, one := range c.sources {
		unpaced(one)
	}
	kept = memory{}
	c.Remember(kept)
	run := c.Start([]model.LyricSource{source})
	return all(t, run), run.Down(), kept
}

// An answer over 4 MB is a failure of the source: neither a text, nor
// "nothing there", and it is not kept.
func TestTooBig(t *testing.T) {
	big := strings.Repeat("la ", 2<<20)
	for source, body := range map[model.LyricSource]string{
		model.SourceLRCLIB: `{"syncedLyrics":"` + big + `"}`,
		model.SourceGenius: `<div class="Lyrics__Container-1">` + big + `</div>`,
	} {
		got, down, kept := served(t, source, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) })
		if len(got) != 0 || len(kept) != 0 || !slices.Contains(down, source) {
			t.Errorf("%s: %d texts, %d kept, down %v", source, len(got), len(kept), down)
		}
	}
}

// A redirect to another host, or to http, is not followed.
func TestForeignRedirect(t *testing.T) {
	for _, to := range []string{"https://127.0.0.1/router", "https://lrc.red.example.org/x", "http://lrc.red/x", "https://lrc.red:8080/x", "https://a@lrc.red/x"} {
		got, down, kept := served(t, model.SourceLRCRed, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/search.json":
				w.Write([]byte(`{"hits":[{"isrc":"DEAB12345678","artist":"Ann","duration":215}]}`))
			case "/s/DEAB12345678.lrc":
				http.Redirect(w, r, to, http.StatusFound)
			default:
				w.Write([]byte("router page"))
			}
		})
		if len(got) != 0 || len(kept) != 0 || !slices.Contains(down, model.SourceLRCRed) {
			t.Errorf("%s: %+v, %d kept, down %v", to, got, len(kept), down)
		}
	}
}

// Within the allowed hosts a redirect is followed.
func TestOwnRedirect(t *testing.T) {
	got, down, _ := served(t, model.SourceUnison, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lyrics" {
			http.Redirect(w, r, "https://unison.boidu.dev/moved", http.StatusFound)
			return
		}
		w.Write([]byte(`{"data":{"format":"plain","lyrics":"ho"}}`))
	})
	if len(got) != 1 || got[0].Text != "ho" || len(down) != 0 {
		t.Errorf("%+v %v", got, down)
	}
}
