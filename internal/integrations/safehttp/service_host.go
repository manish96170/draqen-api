package safehttp

import (
	"net/netip"
	"net/url"
	"strings"
)

// classifyHost returns the normalised host and, for IP literals, the address. Every spelling of an IPv4 address other
// than strict dotted decimal (decimal, octal, hex, short forms) is refused, as is anything outside LDH labels.
func classifyHost(h string) (string, netip.Addr, error) {
	if h == "" || strings.Contains(h, "%") {
		return "", netip.Addr{}, blocked("empty host or zone identifier")
	}
	if strings.HasPrefix(h, "[") {
		if !strings.HasSuffix(h, "]") || !strings.Contains(h, ":") {
			return "", netip.Addr{}, blocked("malformed bracketed host")
		}
		h = h[1 : len(h)-1]
	}
	if strings.Contains(h, ":") {
		ip, err := netip.ParseAddr(h)
		if err != nil {
			return "", netip.Addr{}, blocked("malformed IPv6 literal")
		}
		return ip.String(), ip, nil
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "" || len(h) > 253 {
		return "", netip.Addr{}, blocked("bad host length")
	}
	labels := strings.Split(h, ".")
	for _, l := range labels {
		if !ldh(l) {
			return "", netip.Addr{}, blocked("bad host label")
		}
	}
	if numeric(labels[len(labels)-1]) {
		ip, err := netip.ParseAddr(h)
		if err != nil || !ip.Is4() {
			return "", netip.Addr{}, blocked("non-canonical IPv4 form")
		}
		return h, ip, nil
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return "", netip.Addr{}, blocked("localhost")
	}
	return h, netip.Addr{}, nil
}

func ldh(l string) bool {
	if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// numeric reports a last label that a URL parser would read as part of an IPv4 number: digits only or 0x-prefixed hex.
func numeric(l string) bool {
	if strings.HasPrefix(l, "0x") {
		l = l[2:]
		for i := 0; i < len(l); i++ {
			if c := l[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(l); i++ {
		if l[i] < '0' || l[i] > '9' {
			return false
		}
	}
	return true
}

// CheckHost vets a host as written in a URL (no port): its spelling first, then the address when it is a literal.
func (p Policy) CheckHost(h string) error {
	_, ip, err := classifyHost(h)
	if err != nil {
		return err
	}
	if ip.IsValid() {
		return p.CheckIP(ip)
	}
	return nil
}

// checkURL enforces https, no userinfo, the port allow-list and the host rules; it returns the normalised host.
func checkURL(p Policy, u *url.URL, ports map[string]bool) (string, error) {
	switch {
	case u == nil:
		return "", blocked("no URL")
	case u.Scheme != "https" || u.Opaque != "":
		return "", blocked("https only")
	case u.User != nil:
		return "", blocked("userinfo not allowed")
	case !ports[portOf(u)]:
		return "", blocked("port not allowed")
	}
	host, ip, err := classifyHost(u.Hostname())
	if err != nil {
		return "", err
	}
	if ip.IsValid() {
		if err := p.CheckIP(ip); err != nil {
			return "", err
		}
	}
	return host, nil
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return "443"
}
