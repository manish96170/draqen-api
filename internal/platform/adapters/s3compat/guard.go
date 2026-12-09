package s3compat

import (
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// guardedClient never follows a redirect (a store must not bounce a signed request to another host) and, unless allowLinkLocal, refuses
// to connect to a link-local or metadata address, whatever the name resolved to (this closes DNS rebinding of an allowed host name).
func guardedClient(allowLinkLocal bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowLinkLocal {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || blockedAddr(ap.Addr()) {
				return syscall.EACCES
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = d.DialContext
	tr.Proxy = nil
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
