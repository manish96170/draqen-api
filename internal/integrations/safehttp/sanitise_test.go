package safehttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

func TestDialerErrorsAreSanitisedAtTheSource(t *testing.T) {
	boom := func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.23.45.67"), Port: 443}, Err: errors.New("refused")}
	}
	cases := map[string]*dialer{
		"resolver": newDialer(mustPolicy(t), errDialRes{}, ports443, boom),
		"dial":     newDialer(mustPolicy(t, "10.0.0.0/8"), &seqResolver{answers: [][]netip.Addr{ips("10.23.45.67")}}, ports443, boom),
	}
	for name, d := range cases {
		_, err := d.DialContext(context.Background(), "tcp", "git.example.com:443")
		if !errors.Is(err, ErrTransport) || strings.Contains(err.Error(), "10.23") || strings.Contains(err.Error(), "10.9") || strings.Contains(err.Error(), "internal-dns-secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUpstreamAbortIsSanitised(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }), nil)
	_, err := r.get(t, "https://example.com/")
	if !errors.Is(err, ErrTransport) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("got %v, want a sanitised ErrTransport", err)
	}
}
