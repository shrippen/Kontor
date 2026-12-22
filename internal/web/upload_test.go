package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
