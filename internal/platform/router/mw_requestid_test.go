package router

import (
	"context"
	"strings"
	"testing"
)

func TestRequestID(t *testing.T) {
	h := build(t, Deps{}, handlers(nil))
	cases := []struct {
		in   string
		keep bool
	}{
		{"abc-1.2_X", true}, {strings.Repeat("a", 64), true}, {strings.Repeat("a", 65), false},
		{"has space", false}, {"semi;colon", false}, {"é", false}, {"", false},
	}
	for _, c := range cases {
		got := do(h, "GET", "/v1/things", map[string]string{"X-Request-Id": c.in}, "").Header().Get("X-Request-Id")
		if c.keep != (got == c.in) || got == "" {
			t.Errorf("in %q: got %q", c.in, got)
		}
	}
}

func TestRequestIDRejectsInjection(t *testing.T) {
	for _, s := range []string{"a\r\nSet-Cookie: x=1", "a\nb"} {
		if validRequestID(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestMetaOrigin(t *testing.T) {
	var origin, ip string
	h := build(t, Deps{}, handlers(map[string]Handler{"listThings": captureMeta(&origin, &ip)}))
	for hdr, want := range map[string]string{"cli/1.2": "cli", "UI/3": "ui", "mcp": "mcp", "": "api", "weird": "api"} {
		do(h, "GET", "/v1/things", map[string]string{"X-Draqen-Client": hdr}, "")
		if origin != want {
			t.Errorf("client %q: origin %q want %q", hdr, origin, want)
		}
	}
	if ip != "192.0.2.1" {
		t.Errorf("ip %q", ip)
	}
}

func captureMeta(origin, ip *string) Handler {
	return func(_ context.Context, r *Request) (*Response, error) {
		*origin, *ip = r.Meta.Origin.Type, r.Meta.IP
		return NoContent(), nil
	}
}
