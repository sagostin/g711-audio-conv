package middleware

import (
	"log"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// The proxy header (e.g. X-Forwarded-For) is only believed when the request's
// direct peer is a trusted proxy. Otherwise anyone who can reach the backend
// could claim any IP, which matters for logs and the IP-gated easter egg.
var (
	proxyHeader    = "X-Forwarded-For"
	trustedProxies []netip.Prefix
)

// privateRanges is what "private" expands to: loopback plus RFC 1918 / ULA,
// which covers Docker bridge networks.
var privateRanges = []string{
	"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"::1/128", "fc00::/7",
}

// ConfigureClientIP sets the header to read and the proxies to trust.
// trusted is a comma-separated list of IPs or CIDRs; "private" expands to
// loopback and private ranges; empty trusts no one (the header is ignored).
func ConfigureClientIP(header, trusted string) {
	proxyHeader = header
	trustedProxies = nil
	for _, item := range strings.Split(trusted, ",") {
		item = strings.TrimSpace(item)
		switch {
		case item == "":
			continue
		case strings.EqualFold(item, "private"):
			for _, r := range privateRanges {
				trustedProxies = append(trustedProxies, netip.MustParsePrefix(r))
			}
		case strings.Contains(item, "/"):
			if p, err := netip.ParsePrefix(item); err == nil {
				trustedProxies = append(trustedProxies, p.Masked())
			} else {
				log.Printf("TRUSTED_PROXIES: ignoring invalid CIDR %q", item)
			}
		default:
			if a, err := netip.ParseAddr(item); err == nil {
				trustedProxies = append(trustedProxies, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
			} else {
				log.Printf("TRUSTED_PROXIES: ignoring invalid IP %q", item)
			}
		}
	}
}

func isTrusted(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range trustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// ClientIP returns the real client IP for a request.
//
// If the direct peer is a trusted proxy, the proxy header is read right to
// left, skipping further trusted hops, and the first untrusted address is the
// client. Reading from the right matters: the leftmost entries are whatever
// the client sent and can be forged.
func ClientIP(r *http.Request) string {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	if proxyHeader == "" || !isTrusted(peer) {
		return peer
	}

	var hops []string
	for _, line := range r.Header.Values(proxyHeader) {
		for _, h := range strings.Split(line, ",") {
			if h = strings.TrimSpace(h); h != "" {
				hops = append(hops, h)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		ip := hops[i]
		if host, _, err := net.SplitHostPort(ip); err == nil {
			ip = host // some proxies append a port
		}
		if _, err := netip.ParseAddr(ip); err != nil {
			return peer // garbage in the chain: don't guess
		}
		if !isTrusted(ip) || i == 0 {
			return ip
		}
	}
	return peer
}
