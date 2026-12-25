package main

import (
	"net/http"
	"testing"
	"time"
)

// An unused connection is closed, but after the proxy in front has given it
// up (Caddy 2 min, Traefik 90 s). No deadline for a whole request or answer:
// uploads and long answers take as long as they take.
func TestServerTimeouts(t *testing.T) {
	const proxyIdle = 2 * time.Minute

	server := newServer("", http.NotFoundHandler())
	if server.IdleTimeout <= proxyIdle {
		t.Errorf("IdleTimeout %v, want more than %v", server.IdleTimeout, proxyIdle)
	}
	if server.ReadTimeout != 0 || server.WriteTimeout != 0 {
		t.Errorf("ReadTimeout %v, WriteTimeout %v, want none", server.ReadTimeout, server.WriteTimeout)
	}
}
