package adapters

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeDrainsThenFlushes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener")
	}
	inflight := make(chan struct{})
	release := make(chan struct{})
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(inflight)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})}
	ctx, stop := context.WithCancel(context.Background())
	var order []string
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, srv, ln, HTTPOptions{Shutdown: 5 * time.Second, Flush: func(context.Context) { order = append(order, "flush") }})
	}()
	got := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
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
	order = append(order, "drain")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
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
