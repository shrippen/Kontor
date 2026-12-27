package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"kontor/internal/drivers/notify"
)

// A report that may have come counts as sent; one that was refused does not.
func TestSendReport(t *testing.T) {
	for status, sent := range map[int]bool{http.StatusOK: true, http.StatusBadGateway: true, http.StatusBadRequest: false} {
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		defer target.Close()
		client, err := notify.New(target.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := sendReport(client)(t.Context(), "title", "text"); (err == nil) != sent {
			t.Errorf("%d: %v", status, err)
		}
	}
}
