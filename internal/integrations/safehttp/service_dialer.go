package safehttp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// Resolver is the DNS dependency; tests inject one, production uses the system resolver.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

const (
	dialTimeout = 5 * time.Second
	maxDials    = 4
)

// dialer resolves once per connection, vets every answer, and dials the vetted literal address (the pin), so the
// address checked is the address connected to. control re-checks the socket's real peer as a last line of defence.
type dialer struct {
	policy Policy
	res    Resolver
	ports  map[string]bool
	dial   dialFunc
}

func newDialer(p Policy, r Resolver, ports map[string]bool, dial dialFunc) *dialer {
	d := &dialer{policy: p, res: r, ports: ports, dial: dial}
	if d.res == nil {
		d.res = net.DefaultResolver
	}
	if d.dial == nil {
		d.dial = (&net.Dialer{Timeout: dialTimeout, Control: d.control}).DialContext
	}
	return d
}

func (d *dialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, blocked("network not allowed")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !d.ports[port] {
		return nil, blocked("bad address or port")
	}
	norm, lit, err := classifyHost(host)
	if err != nil {
		return nil, err
	}
	addrs := []netip.Addr{lit}
	if !lit.IsValid() {
		if addrs, err = d.res.LookupNetIP(ctx, "ip", norm); err != nil {
			return nil, err
		}
	}
	if len(addrs) == 0 {
		return nil, errors.New("safehttp: no addresses for host")
	}
	for _, a := range addrs {
		if err := d.policy.CheckIP(a); err != nil {
			return nil, err
		}
	}
	var last error
	for i, a := range addrs {
		if i == maxDials {
			break
		}
		c, err := d.dial(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
		if last = err; ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

func (d *dialer) control(_, address string, _ syscall.RawConn) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || !d.ports[port] {
		return blocked("bad peer address")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return blocked("bad peer address")
	}
	return d.policy.CheckIP(ip)
}
