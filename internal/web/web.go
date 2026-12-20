// Package web serves the pages. So far only the sign of life.
package web

import (
	"io"
	"net/http"
)

// HealthPath answers while the server runs.
const HealthPath = "/healthz"

// Handler returns all routes.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+HealthPath, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	return mux
}
