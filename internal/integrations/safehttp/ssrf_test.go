package safehttp

import (
	"errors"
	"net/netip"
	"testing"
)

func mustPolicy(t *testing.T, cidrs ...string) Policy {
	t.Helper()
	p, err := NewPolicy(cidrs)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var blockedHosts = []string{
	// metadata and loopback, every spelling
	"169.254.169.254", "127.0.0.1", "127.255.255.254", "0.0.0.0", "0.1.2.3", "[::]", "[::1]", "::1",
	"[::ffff:169.254.169.254]", "[::ffff:a9fe:a9fe]", "::ffff:127.0.0.1", "[::ffff:0:127.0.0.1]",
	"2852039166", "0251.0376.0251.0376", "0xa9.0xfe.0xa9.0xfe", "0xA9FEA9FE", "169.254.43518", "127.1", "0177.0.0.1", "017700000001",
	"[fe80::1]", "fe80::1%eth0", "[fe80::1%25eth0]", "169.254.169.254%eth0",
	// private ranges, multicast, shared, reserved, embedded v4
	"10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1", "[fd00::1]", "[fc00::1]", "[fd00:ec2::254]",
	"224.0.0.1", "239.255.255.250", "[ff02::1]", "[ff01::1]", "100.64.0.1", "100.100.100.200", "198.18.0.1", "240.0.0.1", "255.255.255.255",
	"192.0.0.8", "168.63.129.16", "[64:ff9b::a9fe:a9fe]", "[2002:a9fe:a9fe::]", "[2001:0:4136:e378:8000:63bf:3fff:fdd2]", "[::127.0.0.1]",
	// names and malformed
	"localhost", "LOCALHOST.", "foo.localhost", "", ".", "evil.123", "evil.0x7f", "1.2.3.4.5", "a b", "ex\u0430mple.com", "１６９.２５４.１６９.２５４", "[1.2.3.4]",
}

var allowedHosts = []string{"192.0.2.10", "198.51.100.7", "203.0.113.9", "[2001:db8::1]", "2001:db8::1", "example.com", "api.example.com.", "xn--bcher-kva.example", "1.2.3.4"}

func TestCheckHostBlocksEveryForm(t *testing.T) {
	p := mustPolicy(t)
	for _, h := range blockedHosts {
		if err := p.CheckHost(h); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("CheckHost(%q) = %v, want ErrHostBlocked", h, err)
		}
	}
}

func TestCheckHostAllowsPublicAndNames(t *testing.T) {
	p := mustPolicy(t)
	for _, h := range allowedHosts {
		if err := p.CheckHost(h); err != nil {
			t.Errorf("CheckHost(%q) = %v, want nil", h, err)
		}
	}
}

func TestAllowListUnblocksOnlyRFC1918AndULA(t *testing.T) {
	p := mustPolicy(t, "10.0.0.0/8", "192.168.0.0/16", "fd12:3456::/32")
	for _, h := range []string{"10.1.2.3", "192.168.9.9", "[fd12:3456::7]", "[::ffff:10.1.2.3]"} {
		if err := p.CheckHost(h); err != nil {
			t.Errorf("allow-listed %q = %v", h, err)
		}
	}
	for _, h := range []string{"172.16.0.1", "10.1.2.3.4", "127.0.0.1", "169.254.169.254", "224.0.0.1", "[fd00:ec2::254]", "[fd00::1]", "100.64.0.1", "[::1]", "[fe80::1]"} {
		if err := p.CheckHost(h); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("not allow-listed %q = %v, want blocked", h, err)
		}
	}
}

func TestWholeULAAllowListStillBlocksMetadataV6(t *testing.T) {
	p := mustPolicy(t, "fc00::/7", "10.0.0.0/8")
	for _, h := range []string{"[fd00:ec2::254]", "169.254.169.254", "[fe80::1]", "[::1]", "100.100.100.200"} {
		if err := p.CheckHost(h); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("%s = %v, want blocked", h, err)
		}
	}
}

func TestAllowListRefusesNonPrivateRanges(t *testing.T) {
	bad := []string{"0.0.0.0/0", "::/0", "127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "8.8.8.0/24", "10.0.0.0/7", "fc00::/6", "fe80::/10", "::1/128", "not-a-cidr", "10.0.0.1", "", "fd00:ec2::/64"}
	for _, c := range bad {
		if _, err := NewPolicy([]string{c}); err == nil {
			t.Errorf("NewPolicy(%q) accepted", c)
		}
	}
	for _, c := range []string{"10.0.0.0/8", "10.1.0.0/16", "172.16.0.0/12", "192.168.4.0/24", "fc00::/7", "fd12::/16"} {
		if _, err := NewPolicy([]string{c}); err != nil {
			t.Errorf("NewPolicy(%q) = %v", c, err)
		}
	}
}

func TestClassifyHostRefusesZones(t *testing.T) {
	for _, h := range []string{"2001:db8::1%eth0", "[2001:db8::1%25eth0]", "192.0.2.1%eth0"} {
		if _, _, err := classifyHost(h); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("classifyHost(%q) = %v", h, err)
		}
	}
}

func TestCheckIPZoneAndInvalid(t *testing.T) {
	p := mustPolicy(t, "fc00::/7")
	if p.CheckIP(netip.MustParseAddr("fd12::1").WithZone("eth0")) == nil {
		t.Error("zoned address accepted")
	}
	if p.CheckIP(netip.Addr{}) == nil {
		t.Error("invalid address accepted")
	}
}
