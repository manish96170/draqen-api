package safehttp

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// newH2Client serves h over HTTP/2 on loopback; the dial hook sends every pinned address there.
func newH2Client(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	c, err := newWith(Config{CAPEM: certPEM(srv), Resolver: &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10")}}}, dial)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func h2Get(t *testing.T, c *Client) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ProtoMajor != 2 {
		t.Fatalf("negotiated %s, want HTTP/2", resp.Proto)
	}
	return resp
}

func TestHTTP2StillNegotiated(t *testing.T) {
	resp := h2Get(t, newH2Client(t, http.HandlerFunc(ok)))
	_ = resp.Body.Close()
}

func TestR2HTTP2StreamErrorIsSanitised(t *testing.T) {
	resp := h2Get(t, newH2Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})))
	_, err := io.ReadAll(resp.Body)
	if err == nil || strings.Contains(err.Error(), "127.0.0.1") || !errors.Is(err, ErrTransport) {
		t.Fatalf("got %v, want a sanitised ErrTransport", err)
	}
}

func TestR3HTTP2RepeatedGzipFieldsRefused(t *testing.T) {
	c := newH2Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Content-Encoding", "gzip")
		w.Header().Add("Content-Encoding", "gzip")
		_, _ = w.Write(gz(gz([]byte("aaaa"))))
	}))
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if _, err := c.Do(req); !errors.Is(err, ErrEncoding) {
		t.Fatalf("got %v, want ErrEncoding", err)
	}
}
