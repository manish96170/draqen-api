package safehttp

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestDefaultDialerControlBlocksLoopbackSocket(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	d := newDialer(mustPolicy(t), nil, map[string]bool{port: true}, nil)
	c, err := d.dial(context.Background(), "tcp", ln.Addr().String())
	if err == nil {
		_ = c.Close()
	}
	if !errors.Is(err, ErrHostBlocked) {
		t.Fatalf("default dialer reached loopback: %v", err)
	}
}

func TestControlRecheckAtSocketLevel(t *testing.T) {
	d := newDialer(mustPolicy(t), nil, ports443, nil)
	for _, a := range []string{"169.254.169.254:443", "127.0.0.1:443", "[::1]:443", "[fe80::1]:443"} {
		if err := d.control("tcp", a, nil); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("control(%s) = %v", a, err)
		}
	}
	if err := d.control("tcp", "192.0.2.10:443", nil); err != nil {
		t.Errorf("control public = %v", err)
	}
}
