package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kontor/internal/services/inbox"
)

// An upload over the limit is refused by its size, before it is read.
func TestUploadTooBig(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/eingang/hochladen", strings.NewReader(""))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	req.ContentLength = uploadLimit + 1
	out := httptest.NewRecorder()
	(&server{}).upload(out, req)
	if to := out.Header().Get("Location"); to != "/eingang?hochgeladen=toobig" {
		t.Errorf("%d %q", out.Code, to)
	}
}

// A full disk, as the inbox names it, has a text of its own.
func TestUploadFull(t *testing.T) {
	if why := whyNot(fmt.Errorf("%w: disk", inbox.ErrNoRoom)); why != "full" {
		t.Errorf("why %q", why)
	}
}
