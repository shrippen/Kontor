package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// Proxy is a trusted proxy in kontor.yaml, an address or a network:
// "172.18.0.5" or "172.18.0.0/16".
type Proxy struct{ network netip.Prefix }

// errProxy says what an entry of trusted_proxies has to be.
var errProxy = fault(faultProxy, errors.New("trusted_proxies: need an address or a network such as 172.18.0.5 or 172.18.0.0/16"), "trusted_proxies")

// UnmarshalText reads one entry. It refuses a network of every address, as
// then anyone could name any sender.
func (p *Proxy) UnmarshalText(text []byte) error {
	entry := string(text)
	if !strings.Contains(entry, "/") {
		// Without a length it is one address: all of its bits.
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" {
			entry = netip.PrefixFrom(addr, addr.BitLen()).String()
		}
	}
	// Senders are compared without zone, and IPv4 as such.
	network, err := netip.ParsePrefix(entry)
	if err != nil || network.Addr().Is4In6() {
		return fmt.Errorf("%w, got %q", errProxy, string(text))
	}
	if network.Bits() == 0 {
		return fault(faultProxyAll, fmt.Errorf("trusted_proxies: %q would trust every address; name only your proxy", entry), "trusted_proxies")
	}
	p.network = network.Masked()
	return nil
}

// Proxies are the trusted proxies as networks.
func (s Settings) Proxies() []netip.Prefix {
	var out []netip.Prefix
	for _, proxy := range s.TrustedProxies {
		out = append(out, proxy.network)
	}
	return out
}

// String writes the entry as in kontor.yaml, one address without a length.
func (p Proxy) String() string {
	if p.network.IsSingleIP() {
		return p.network.Addr().String()
	}
	return p.network.String()
}
