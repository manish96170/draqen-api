package safehttp

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestR2MultipleEncodingHeaders(t *testing.T) {
	for _, vals := range [][]string{{"identity", "gzip"}, {"identity, gzip"}, {"gzip, br"}} {
		r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			for _, v := range vals {
				w.Header().Add("Content-Encoding", v)
			}
			_, _ = w.Write([]byte("xx"))
		}), nil)
		req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		if _, err := r.cl.Do(req); !errors.Is(err, ErrEncoding) {
			t.Errorf("%q = %v, want ErrEncoding", vals, err)
		}
	}
	ok1 := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "identity")
		_, _ = w.Write([]byte("xx"))
	}), nil)
	if resp, err := ok1.get(t, "https://example.com/"); err != nil {
		t.Errorf("identity refused: %v", err)
	} else {
		_ = resp.Body.Close()
	}
}

func TestR2ReadErrorRedaction(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 100000\r\n\r\npartial")
		if tc, ok := conn.(*tls.Conn); ok {
			if raw, ok := tc.NetConn().(*net.TCPConn); ok {
				_ = raw.SetLinger(0)
			}
		}
		_ = conn.Close()
	}), nil)
	resp, err := r.get(t, "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(resp.Body)
	cerr := resp.Body.Close()
	if !errors.Is(err, ErrTransport) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("read error = %v, want a sanitised ErrTransport", err)
	}
	if cerr != nil && strings.Contains(cerr.Error(), "127.0.0.1") {
		t.Errorf("close error leaks: %v", cerr)
	}
}

func TestR2PersistentRedirectRetryAfterIsResumable(t *testing.T) {
	var next atomic.Int32
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/next" {
			next.Add(1)
			ok(w, req)
			return
		}
		w.Header().Set("Retry-After", "10")
		w.Header().Set("Location", "/next")
		w.WriteHeader(http.StatusFound)
	}), nil)
	for i := 0; i < 3; i++ {
		resp, err := r.get(t, "https://example.com/")
		if err != nil || resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/next" {
			t.Fatalf("round %d: %v %v", i, resp, err)
		}
		_ = resp.Body.Close()
		var ra *RetryAfterError
		if _, err := r.get(t, "https://example.com/next"); !errors.As(err, &ra) {
			t.Fatalf("round %d: following inside the wait = %v", i, err)
		}
		r.clk.Advance(10 * time.Second)
		resp, err = r.get(t, "https://example.com/next")
		if err != nil {
			t.Fatalf("round %d after the wait: %v", i, err)
		}
		_ = resp.Body.Close()
	}
	if next.Load() != 3 {
		t.Fatalf("/next reached %d times, want 3", next.Load())
	}
}

func TestR2RedirectRetryAfterNeverReplaysAPost(t *testing.T) {
	var applied atomic.Int32
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		applied.Add(1)
		w.Header().Set("Retry-After", "10")
		w.Header().Set("Location", "/next")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}), nil)
	req, _ := http.NewRequest(http.MethodPost, "https://example.com/", strings.NewReader("op"))
	resp, err := r.cl.Do(req)
	if err != nil || resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("got %v, %v: the caller must see that the request was sent", resp, err)
	}
	_ = resp.Body.Close()
	if errors.Is(err, ErrRetryAfter) || applied.Load() != 1 {
		t.Fatalf("applied %d", applied.Load())
	}
}

type badCloser struct{ io.Reader }

func (badCloser) Close() error {
	return &net.OpError{Op: "close", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.1.2.3"), Port: 443}, Err: errors.New("boom")}
}

func TestLimitedCloseErrorIsSanitised(t *testing.T) {
	err := limitBody(badCloser{strings.NewReader("x")}, 10).Close()
	if !errors.Is(err, ErrTransport) || strings.Contains(err.Error(), "10.1.2.3") {
		t.Fatalf("got %v", err)
	}
}

func TestR2HTTP2StreamErrorIsSanitised(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}), nil)
	resp, err := r.get(t, "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(resp.Body)
	if err == nil || strings.Contains(err.Error(), "127.0.0.1") || (!errors.Is(err, ErrTransport) && !errors.Is(err, io.EOF)) {
		t.Fatalf("got %v", err)
	}
}
