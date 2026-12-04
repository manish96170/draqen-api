package safehttp

import (
	"fmt"
	"net/netip"
)

func prefixes(s ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(s))
	for i, v := range s {
		out[i] = netip.MustParsePrefix(v)
	}
	return out
}

var (
	// Only these ranges can be unblocked by the allow-list (RFC 1918 and ULA). Loopback, link-local and multicast never can.
	unblockable = prefixes("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7")
	// Denied in every configuration, including inside an allow-listed private range.
	hardDeny = prefixes(
		"0.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "192.0.0.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "224.0.0.0/4", "240.0.0.0/4", "168.63.129.16/32", "fd00:ec2::/64")
	// IPv6 is allowed only inside global unicast, minus the tunnel prefixes that embed IPv4 (Teredo, 6to4).
	v6Global = netip.MustParsePrefix("2000::/3")
	v6Tunnel = prefixes("2001::/32", "2002::/16")
)

// Policy decides which resolved addresses may be dialled. The zero value blocks everything private.
type Policy struct{ allow []netip.Prefix }

// NewPolicy builds a Policy from the caller-supplied `integrations.private_host_cidrs` value.
// Each CIDR must lie inside RFC 1918 or ULA space and outside the always-denied ranges; anything else is refused.
func NewPolicy(cidrs []string) (Policy, error) {
	var p Policy
	for _, c := range cidrs {
		pf, err := netip.ParsePrefix(c)
		if err != nil {
			return Policy{}, fmt.Errorf("safehttp: allow-list entry %q: %w", c, err)
		}
		pf = pf.Masked()
		if !within(pf, unblockable) || within(pf, hardDeny) {
			return Policy{}, fmt.Errorf("safehttp: allow-list entry %q is outside RFC 1918 and ULA space", c)
		}
		p.allow = append(p.allow, pf)
	}
	return p, nil
}

func within(p netip.Prefix, set []netip.Prefix) bool {
	for _, s := range set {
		if s.Addr().Is4() == p.Addr().Is4() && s.Bits() <= p.Bits() && s.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func contains(set []netip.Prefix, ip netip.Addr) bool {
	for _, s := range set {
		if s.Contains(ip) {
			return true
		}
	}
	return false
}

// CheckIP returns ErrHostBlocked unless ip is a public unicast address or an allow-listed private one.
func (p Policy) CheckIP(ip netip.Addr) error {
	if !ip.IsValid() || ip.Zone() != "" {
		return blocked("invalid address")
	}
	ip = ip.Unmap()
	switch {
	case contains(hardDeny, ip):
		return blocked("reserved address")
	case contains(unblockable, ip):
		if contains(p.allow, ip) {
			return nil
		}
		return blocked("private address")
	case ip.Is4():
		return nil
	case v6Global.Contains(ip) && !contains(v6Tunnel, ip):
		return nil
	}
	return blocked("non-global address")
}
