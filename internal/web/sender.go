package web

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// A sender is who wrong passwords are counted for. Behind a trusted proxy
// that is the one the proxy names, each proxy adding to the right:
//
//	X-Forwarded-For: claimed, sender, proxy    RemoteAddr: proxy
//	                          ▲ the first from the right that is no proxy
const forwardedFor = "X-Forwarded-For"

// senderBits6 is the part of an IPv6 address that names a sender: one line
// gets a /64 at least, and may pick any address in it.
const senderBits6 = 64

// sender names who sent the request: an IPv4 address or an IPv6 /64.
func (s *server) sender(r *http.Request) string {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	from := plain(remote.Addr())
	if s.isProxy(from) {
		if named, ok := s.forwarded(r.Header.Values(forwardedFor)); ok {
			from = named
		}
	}
	if from.Is6() {
		return netip.PrefixFrom(from, senderBits6).Masked().String()
	}
	return from.String()
}

// forwarded is the last address in these lines that is no trusted proxy; false
// if there is none, or something unreadable stands where it should.
func (s *server) forwarded(lines []string) (netip.Addr, bool) {
	for _, entry := range slices.Backward(strings.Split(strings.Join(lines, ","), ",")) {
		addr, ok := parseForwarded(strings.TrimSpace(entry))
		if !ok {
			break
		}
		if !s.isProxy(addr) {
			return addr, true
		}
	}
	return netip.Addr{}, false
}

// parseForwarded reads one entry: 192.0.2.1, 192.0.2.1:80, 2001:db8::1,
// [2001:db8::1] or [2001:db8::1]:80.
func parseForwarded(entry string) (netip.Addr, bool) {
	if with, err := netip.ParseAddrPort(entry); err == nil {
		return plain(with.Addr()), true
	}
	if inner, ok := strings.CutPrefix(entry, "["); ok {
		entry, ok = strings.CutSuffix(inner, "]")
		if !ok {
			return netip.Addr{}, false
		}
	}
	addr, err := netip.ParseAddr(entry)
	return plain(addr), err == nil
}

// plain is an address without the forms that make one look like two: IPv4
// written as IPv6, and the zone.
func plain(addr netip.Addr) netip.Addr { return addr.Unmap().WithZone("") }

func (s *server) isProxy(addr netip.Addr) bool {
	return slices.ContainsFunc(s.trusted, func(network netip.Prefix) bool { return network.Contains(addr) })
}
