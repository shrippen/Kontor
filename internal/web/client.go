package web

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// v6Network is the part of an IPv6 address one place holds; one home gets
// a whole /64, so counting single addresses would count it many times.
const v6Network = 64

// clientOf names the place a request comes from, to limit guessing per
// place: the address without port, the one the proxy saw behind a proxy
// from kontor.yaml, an IPv6 address by its /64.
func clientOf(r *http.Request, proxies []string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	// The last entry is the one the proxy added; the rest the sender wrote.
	forwarded := r.Header.Get("X-Forwarded-For")
	if forwarded != "" && slices.Contains(proxies, host) {
		host = strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
	}

	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.Unmap().Is6() {
		return host
	}
	network, _ := addr.Prefix(v6Network)
	return network.Addr().String()
}
