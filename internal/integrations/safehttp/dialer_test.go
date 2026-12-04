package safehttp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
)

type seqResolver struct {
	mu      sync.Mutex
	answers [][]netip.Addr
	calls   int
}

func (r *seqResolver) LookupNetIP(_ context.Context, _, _ string) ([]netip.Addr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.calls
	if i >= len(r.answers) {
		i = len(r.answers) - 1
	}
	r.calls++
	return r.answers[i], nil
}

type dialRec struct {
	mu    sync.Mutex
	addrs []string
}

func (d *dialRec) dial(_ context.Context, _, addr string) (net.Conn, error) {
	d.mu.Lock()
	d.addrs = append(d.addrs, addr)
	d.mu.Unlock()
	c, _ := net.Pipe()
	return c, nil
}

func ips(s ...string) []netip.Addr {
	var out []netip.Addr
	for _, v := range s {
		out = append(out, netip.MustParseAddr(v))
	}
	return out
}

func newTestDialer(t *testing.T, p Policy, r Resolver) (*dialer, *dialRec) {
	t.Helper()
	rec := &dialRec{}
	return newDialer(p, r, ports443, rec.dial), rec
}

func TestDialPinsResolvedAddress(t *testing.T) {
	d, rec := newTestDialer(t, mustPolicy(t), &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10")}})
	c, err := d.DialContext(context.Background(), "tcp", "example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if len(rec.addrs) != 1 || rec.addrs[0] != "192.0.2.10:443" {
		t.Fatalf("dialed %v, want the pinned literal address", rec.addrs)
	}
}

func TestDialRebindingSecondAnswerPrivateIsBlocked(t *testing.T) {
	r := &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10"), ips("169.254.169.254")}}
	d, rec := newTestDialer(t, mustPolicy(t), r)
	c, err := d.DialContext(context.Background(), "tcp", "rebind.example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if _, err := d.DialContext(context.Background(), "tcp", "rebind.example.com:443"); !errors.Is(err, ErrHostBlocked) {
		t.Fatalf("second dial = %v, want ErrHostBlocked", err)
	}
	if len(rec.addrs) != 1 {
		t.Fatalf("private address was dialed: %v", rec.addrs)
	}
	if r.calls != 2 {
		t.Fatalf("resolver calls = %d, want one per dial", r.calls)
	}
}

func TestDialMixedAnswerBlocksTheWholeName(t *testing.T) {
	for _, mixed := range [][]string{{"192.0.2.10", "127.0.0.1"}, {"127.0.0.1", "192.0.2.10"}, {"2001:db8::1", "::ffff:169.254.169.254"}} {
		d, rec := newTestDialer(t, mustPolicy(t), &seqResolver{answers: [][]netip.Addr{ips(mixed...)}})
		if _, err := d.DialContext(context.Background(), "tcp", "mixed.example.com:443"); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("%v = %v, want ErrHostBlocked", mixed, err)
		}
		if len(rec.addrs) != 0 {
			t.Errorf("%v dialed %v", mixed, rec.addrs)
		}
	}
}

func TestDialRefusals(t *testing.T) {
	r := &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10")}}
	d, rec := newTestDialer(t, mustPolicy(t), r)
	for _, addr := range []string{"169.254.169.254:443", "[::ffff:169.254.169.254]:443", "example.com:8443", "example.com:80", "example.com", "localhost:443", "0xa9fea9fe:443"} {
		if _, err := d.DialContext(context.Background(), "tcp", addr); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("%s = %v, want ErrHostBlocked", addr, err)
		}
	}
	if _, err := d.DialContext(context.Background(), "unix", "example.com:443"); !errors.Is(err, ErrHostBlocked) {
		t.Errorf("unix network = %v", err)
	}
	if len(rec.addrs) != 0 || r.calls != 0 {
		t.Fatalf("dialed %v after %d lookups; refusals must come first", rec.addrs, r.calls)
	}
}

func TestDialNoAnswerAndAllowListedPrivate(t *testing.T) {
	d, _ := newTestDialer(t, mustPolicy(t), &seqResolver{answers: [][]netip.Addr{nil}})
	if _, err := d.DialContext(context.Background(), "tcp", "example.com:443"); err == nil {
		t.Error("empty answer dialed")
	}
	d, rec := newTestDialer(t, mustPolicy(t, "10.0.0.0/8"), &seqResolver{answers: [][]netip.Addr{ips("10.1.2.3")}})
	c, err := d.DialContext(context.Background(), "tcp", "git.example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if rec.addrs[0] != "10.1.2.3:443" {
		t.Fatalf("dialed %v", rec.addrs)
	}
}
