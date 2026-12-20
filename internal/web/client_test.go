package web

import (
	"net/http/httptest"
	"testing"
)

// A client is its address without port; X-Forwarded-For counts only from
// a proxy named in kontor.yaml, and IPv6 counts by its /64 network.
func TestClientOf(t *testing.T) {
	proxies := []string{"10.0.0.2"}
	cases := []struct{ remote, forwarded, want string }{
		{"192.0.2.1:5000", "", "192.0.2.1"},
		{"192.0.2.1:5001", "198.51.100.7", "192.0.2.1"},            // not a proxy: header ignored
		{"10.0.0.2:4000", "1.2.3.4, 198.51.100.7", "198.51.100.7"}, // the proxy's own entry
		{"10.0.0.2:4000", "", "10.0.0.2"},
		{"[2001:db8:1:2:aaaa::1]:80", "", "2001:db8:1:2::"},
		{"[2001:db8:1:2:bbbb::9]:81", "", "2001:db8:1:2::"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/anmelden", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := clientOf(r, proxies); got != c.want {
			t.Errorf("%s %q: %s, want %s", c.remote, c.forwarded, got, c.want)
		}
	}
}
