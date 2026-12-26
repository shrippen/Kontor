package web

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"kontor/internal/services/auth"
)

// A sender is who wrong passwords are counted for. Behind a trusted proxy
// that is the one the proxy names, each proxy adding to the right:
//
//	X-Forwarded-For: claimed, sender, proxy    RemoteAddr: proxy
//	                          ▲ the first from the right that is no proxy
const forwardedFor = "X-Forwarded-For"

// The parts of an IPv6 address that name a sender and its group: one line gets
// a /64 at least and may pick any address in it, and often more, up to a /48.
const (
	senderBits6 = 64
	groupBits6  = 48
)

// sender tells who sent the request: an IPv4 address, or an IPv6 /64 in the
// group of its /48.
func (s *server) sender(r *http.Request) auth.Sender {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return auth.Sender{Name: r.RemoteAddr}
	}

	from := plain(remote.Addr())
	if s.isProxy(from) {
		if named, ok := s.forwarded(r.Header.Values(forwardedFor)); ok {
			from = named
		}
	}
	if from.Is4() {
		return auth.Sender{Name: from.String()}
	}
	return auth.Sender{Name: network(from, senderBits6), Group: network(from, groupBits6)}
}

// network writes the network of this many bits that holds an address.
func network(addr netip.Addr, bits int) string {
	return netip.PrefixFrom(addr, bits).Masked().String()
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
	return slices.ContainsFunc(s.trusted, func(proxies netip.Prefix) bool { return proxies.Contains(addr) })
}
