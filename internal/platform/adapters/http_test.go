package adapters

import (
	"context"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

// memListener is an in-memory net.Listener: no socket is opened.
type memListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newMemListener() *memListener {
	return &memListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *memListener) Addr() net.Addr { return pipeAddr{} }

func (l *memListener) dial(context.Context, string, string) (net.Conn, error) {
	c, s := net.Pipe()
	select {
	case l.conns <- s:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "mem" }
func (pipeAddr) String() string  { return "mem" }

func TestServeDrainsThenFlushes(t *testing.T) {
	ln := newMemListener()
	inflight := make(chan struct{})
	release := make(chan struct{})
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(inflight)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})}
	ctx, stop := context.WithCancel(context.Background())
	var mu sync.Mutex
	var order []string
	note := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, srv, ln, HTTPOptions{Shutdown: 5 * time.Second, Flush: func(context.Context) { note("flush") }})
	}()
	got := make(chan int, 1)
	go func() {
		c := &http.Client{Transport: &http.Transport{DialContext: ln.dial}}
		resp, err := c.Get("http://mem/")
		if err != nil {
			got <- 0
			return
		}
		_ = resp.Body.Close()
		got <- resp.StatusCode
	}()
	<-inflight
	stop()
	time.Sleep(50 * time.Millisecond)
	note("drain")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if code := <-got; code != http.StatusNoContent || len(order) != 2 || order[0] != "drain" || order[1] != "flush" {
		t.Fatalf("code %d order %v", code, order)
	}
}

func TestPprofLoopbackOnly(t *testing.T) {
	for addr, ok := range map[string]bool{"127.0.0.1:6060": true, "[::1]:6060": true, "0.0.0.0:6060": false, ":6060": false, "10.0.0.5:6060": false, "localhost:6060": false, "x": false} {
		if loopback(addr) != ok {
			t.Errorf("%s: want %v", addr, ok)
		}
	}
	err := Serve(context.Background(), &http.Server{}, nil, HTTPOptions{PprofAddr: "0.0.0.0:6060"})
	if err != ErrPprofAddr {
		t.Fatalf("got %v", err)
	}
}
