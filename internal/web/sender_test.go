package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

const (
	stranger = "203.0.113.7:40000"
	owner    = "198.51.100.4:40000"
	wrongOne = "wrong one!"
)

// signInFrom posts a password as if the connection came from remote, with
// these lines of X-Forwarded-For, and returns the status.
func signInFrom(server *httptest.Server, remote, password string, forwarded ...string) int {
	form := url.Values{"passwort": {password}}
	req := httptest.NewRequest(http.MethodPost, "/anmelden", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remote
	for _, line := range forwarded {
		req.Header.Add("X-Forwarded-For", line)
	}
	res := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(res, req)
	return res.Code
}

// guessFrom uses up the guesses of one sender.
func guessFrom(t *testing.T, server *httptest.Server, remote string, forwarded ...string) {
	t.Helper()
	for i := range 5 {
		if got := signInFrom(server, remote, wrongOne, forwarded...); got != http.StatusUnauthorized {
			t.Fatalf("guess %d from %s %q: %d", i, remote, forwarded, got)
		}
	}
}

// proxies holds the trusted proxies of the server a test starts next.
var proxies = map[*testing.T][]netip.Prefix{}

// behind starts a site behind these trusted proxies.
func behind(t *testing.T, networks ...string) *httptest.Server {
	t.Helper()
	var trusted []netip.Prefix
	for _, network := range networks {
		trusted = append(trusted, netip.MustParsePrefix(network))
	}
	keep(t, proxies, t, trusted)
	return site(t)
}

// Behind a trusted proxy the sender is the one it names, the last that is no
// trusted proxy; anything left of it is what the sender claimed.
func TestSignInForwarded(t *testing.T) {
	const proxy = "172.18.0.2:5000"
	for _, c := range []struct {
		name string
		// guessed and then are X-Forwarded-For of the guesses and of the
		// right password; same says whether both are one sender.
		guessed, then []string
		same          bool
	}{
		{"two senders", []string{"203.0.113.7"}, []string{"198.51.100.4"}, false},
		{"one sender", []string{"203.0.113.7"}, []string{"203.0.113.7"}, true},
		{"claimed before", []string{"203.0.113.7"}, []string{"10.9.9.9, 203.0.113.7"}, true},
		{"claimed in its own line", []string{"203.0.113.7"}, []string{"10.9.9.9", "203.0.113.7"}, true},
		{"two proxies", []string{"203.0.113.7"}, []string{"203.0.113.7, 172.18.0.3"}, true},
		{"two proxies, two lines", []string{"203.0.113.7"}, []string{"203.0.113.7", "172.18.0.3", "172.18.0.4"}, true},
		{"spaces", []string{"203.0.113.7"}, []string{"  203.0.113.7 ,172.18.0.3 "}, true},
		{"port", []string{"203.0.113.7:1234"}, []string{"203.0.113.7"}, true},
		{"mapped", []string{"::ffff:203.0.113.7"}, []string{"203.0.113.7"}, true},
		{"IPv6 in one /64", []string{"2001:db8:0:1::1"}, []string{"2001:db8:0:1:ffff::2"}, true},
		{"IPv6 in another /64", []string{"2001:db8:0:1::1"}, []string{"2001:db8:0:2::1"}, false},
		{"IPv6 in brackets", []string{"[2001:db8::1]"}, []string{"2001:db8::1"}, true},
		{"IPv6 with port", []string{"[2001:db8::1]:443"}, []string{"2001:db8::1"}, true},
		{"zone", []string{"fe80::1%eth0"}, []string{"fe80::1%eth1"}, true},
		{"unknown is the proxy", []string{"unknown"}, nil, true},
		{"unknown after a claim", []string{"203.0.113.7, unknown"}, nil, true},
		{"empty at the end", []string{"203.0.113.7,"}, nil, true},
		{"only proxies", []string{"172.18.0.3"}, nil, true},
		{"unreadable left of the sender", []string{"unknown, 203.0.113.7"}, []string{"203.0.113.7"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := behind(t, "172.18.0.0/16", "fd00::/8")
			guessFrom(t, server, proxy, c.guessed...)
			want := http.StatusSeeOther
			if c.same {
				want = http.StatusTooManyRequests
			}
			if got := signInFrom(server, proxy, password, c.then...); got != want {
				t.Errorf("%q then %q: %d, want %d", c.guessed, c.then, got, want)
			}
		})
	}
}

// Who is no trusted proxy cannot pick a sender, without and with a proxy set.
func TestSignInForged(t *testing.T) {
	for name, networks := range map[string][]string{"no proxy": nil, "a proxy": {"172.18.0.0/16"}} {
		t.Run(name, func(t *testing.T) {
			server := behind(t, networks...)
			guessFrom(t, server, stranger, "198.51.100.4")
			if got := signInFrom(server, stranger, password, "192.0.2.1"); got != http.StatusTooManyRequests {
				t.Errorf("another forged sender: %d, want 429", got)
			}
			if got := signInFrom(server, owner, password, "203.0.113.7"); got != http.StatusSeeOther {
				t.Errorf("owner: %d, want 303", got)
			}
		})
	}
}

// Without a proxy set, all behind one share its limit.
func TestSignInNoProxies(t *testing.T) {
	server := site(t)
	guessFrom(t, server, "172.18.0.2:5000", "203.0.113.7")
	if got := signInFrom(server, "172.18.0.2:5001", password, "198.51.100.4"); got != http.StatusTooManyRequests {
		t.Errorf("%d, want 429", got)
	}
}

// A connection counts by its address, not its port; IPv6 by its /64.
func TestSignInRemote(t *testing.T) {
	for _, c := range []struct{ guessed, then string }{
		{"203.0.113.7:1", "203.0.113.7:2"},
		{"203.0.113.7:1", "[::ffff:203.0.113.7]:2"},
		{"[2001:db8:0:1::1]:1", "[2001:db8:0:1:ffff::2]:2"},
		{"[fe80::1%eth0]:1", "[fe80::1%eth1]:2"},
	} {
		server := site(t)
		guessFrom(t, server, c.guessed)
		if got := signInFrom(server, c.then, password); got != http.StatusTooManyRequests {
			t.Errorf("%s then %s: %d, want 429", c.guessed, c.then, got)
		}
	}
}

// A stranger who guesses wrong locks out only himself.
func TestSignInStranger(t *testing.T) {
	server := site(t)
	guessFrom(t, server, stranger)
	if got := signInFrom(server, stranger, password); got != http.StatusTooManyRequests {
		t.Errorf("stranger: %d, want 429", got)
	}
	if got := signInFrom(server, owner, password); got != http.StatusSeeOther {
		t.Errorf("owner: %d, want 303", got)
	}
}

// One line gets up to a /48, which has many /64: guessing from them cannot
// lock out who is elsewhere.
func TestSignInManyNetworks(t *testing.T) {
	for _, c := range []struct {
		name, address  string
		networks, each int
	}{
		{"20 /64 of a /56", "[2001:db8:0:1%02x::1]:1", 20, 5},
		{"256 /56 of a /48", "[2001:db8:0:%x00::1]:1", 256, 1},
	} {
		server := site(t)
		for i := range c.networks {
			for range c.each {
				signInFrom(server, fmt.Sprintf(c.address, i), wrongOne)
			}
		}
		for who, want := range map[string]int{owner: http.StatusSeeOther, "[2001:db8:1::1]:1": http.StatusSeeOther,
			"[2001:db8:0:ffff::1]:1": http.StatusTooManyRequests} {
			if got := signInFrom(server, who, password); got != want {
				t.Errorf("%s, then %s: %d, want %d", c.name, who, got, want)
			}
		}
	}
}

// A /48 gets 20 guesses, and not one more.
func TestSignInNetworkLimit(t *testing.T) {
	server := site(t)
	for i := range 4 {
		guessFrom(t, server, fmt.Sprintf("[2001:db8:0:%x::1]:1", i))
	}
	if got := signInFrom(server, "[2001:db8:0:9::1]:1", wrongOne); got != http.StatusTooManyRequests {
		t.Errorf("guess 21 of a /48: %d, want 429", got)
	}
}

// IPv4 has no such network: 20 guesses from 4 addresses are 4 senders.
func TestSignInIPv4Apart(t *testing.T) {
	server := site(t)
	for i := range 4 {
		guessFrom(t, server, fmt.Sprintf("203.0.113.%d:1", i+1))
	}
	if got := signInFrom(server, owner, password); got != http.StatusSeeOther {
		t.Errorf("owner: %d, want 303", got)
	}
}

// A link-local proxy comes with a zone, which the setting does not have.
func TestSignInProxyZone(t *testing.T) {
	const proxy = "[fe80::1%eth0]:5000"
	server := behind(t, "fe80::1/128")
	guessFrom(t, server, proxy, "203.0.113.7")
	if got := signInFrom(server, proxy, password, "198.51.100.4"); got != http.StatusSeeOther {
		t.Errorf("another sender: %d, want 303", got)
	}
}
