package s3compat

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// guardedClient never follows a redirect (a store must not bounce a signed request to another host), never uses a proxy from the
// environment, and, unless allowLinkLocal, refuses to connect to a link-local or metadata address, whatever the name resolved to (this
// closes DNS rebinding of an allowed host name).
func guardedClient(allowLinkLocal bool) *http.Client { return guardedClientWith(allowLinkLocal, nil) }

// guardedClientWith is guardedClient with a test seam: pin maps a host name to the address to dial instead of resolving it, so a test can
// make a name "resolve" to a blocked or an allowed address. It is nil in production.
func guardedClientWith(allowLinkLocal bool, pin func(host string) (string, bool)) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowLinkLocal {
		d.Control = dialControl
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && pin != nil {
			if ip, ok := pin(host); ok {
				addr = net.JoinHostPort(ip, port)
			}
		}
		return d.DialContext(ctx, network, addr)
	}
	tr.Proxy = nil
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// dialControl runs on the resolved address just before connect.
func dialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || blockedAddr(ap.Addr()) {
		return syscall.EACCES
	}
	return nil
}
