package router

import (
	"context"
	"testing"
)

// allowList maps origin to workspace ("" = any).
func allowList(a map[string]string) OriginPolicy {
	return func(_ context.Context, origin, ws string) bool {
		w, ok := a[origin]
		return ok && (w == "" || w == ws)
	}
}

func TestCORS(t *testing.T) {
	h := build(t, Deps{Origins: allowList(map[string]string{"https://app.example.test": "", "https://ws.example.test": "acme"})}, handlers(nil))
	get := func(origin, ws string) map[string]string {
		hdr := map[string]string{"Origin": origin, "X-Draqen-Workspace": ws}
		w := do(h, "GET", "/v1/things", hdr, "")
		return map[string]string{"acao": w.Header().Get("Access-Control-Allow-Origin"), "vary": w.Header().Get("Vary"),
			"cred": w.Header().Get("Access-Control-Allow-Credentials"), "expose": w.Header().Get("Access-Control-Expose-Headers")}
	}
	if g := get("https://app.example.test", ""); g["acao"] != "https://app.example.test" || g["vary"] != "Origin" || g["cred"] != "" || g["expose"] == "" {
		t.Errorf("allowed: %v", g)
	}
	if g := get("https://ws.example.test", "acme"); g["acao"] != "https://ws.example.test" {
		t.Errorf("workspace origin for its workspace: %v", g)
	}
	for _, c := range [][2]string{{"https://ws.example.test", "other"}, {"https://evil.example.test", ""}, {"null", ""}, {"", ""}} {
		if g := get(c[0], c[1]); g["acao"] != "" || g["vary"] != "Origin" {
			t.Errorf("%v must not be echoed: %v", c, g)
		}
	}
}

func TestPreflight(t *testing.T) {
	var called bool
	h := build(t, Deps{Origins: allowList(map[string]string{"https://app.example.test": ""})}, handlers(map[string]Handler{
		"listThings": func(context.Context, *Request) (*Response, error) { called = true; return NoContent(), nil },
	}))
	pf := func(origin, method, headers string) (int, map[string]string) {
		w := do(h, "OPTIONS", "/v1/things", map[string]string{"Origin": origin, "Access-Control-Request-Method": method,
			"Access-Control-Request-Headers": headers}, "")
		return w.Code, map[string]string{"acao": w.Header().Get("Access-Control-Allow-Origin"), "m": w.Header().Get("Access-Control-Allow-Methods"),
			"h": w.Header().Get("Access-Control-Allow-Headers"), "cred": w.Header().Get("Access-Control-Allow-Credentials")}
	}
	code, g := pf("https://app.example.test", "POST", "authorization, Content-Type")
	if code != 204 || g["acao"] != "https://app.example.test" || g["h"] != "Authorization, Content-Type" || g["m"] == "" || g["cred"] != "" {
		t.Fatalf("allowed preflight: %d %v", code, g)
	}
	for name, c := range map[string][3]string{"origin": {"https://evil.example.test", "POST", ""}, "method": {"https://app.example.test", "TRACE", ""},
		"header": {"https://app.example.test", "POST", "x-evil"}} {
		if code, g := pf(c[0], c[1], c[2]); code != 403 || g["acao"] != "" {
			t.Errorf("%s: %d %v", name, code, g)
		}
	}
	if called {
		t.Fatal("a preflight reached the handler")
	}
	if w := do(h, "OPTIONS", "/v1/nope", map[string]string{"Origin": "https://app.example.test", "Access-Control-Request-Method": "GET"}, ""); w.Code != 204 {
		t.Fatalf("preflight is path-agnostic and reveals no routes: %d", w.Code)
	}
}

func TestCORSErrorResponsesDecorated(t *testing.T) {
	h := build(t, Deps{Origins: allowList(map[string]string{"https://app.example.test": ""})}, handlers(nil))
	w := do(h, "GET", "/v1/nope", map[string]string{"Origin": "https://app.example.test"}, "")
	if w.Code != 404 || w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.test" {
		t.Fatalf("404 lacks CORS: %d %v", w.Code, w.Header())
	}
	if w := do(build(t, Deps{}, handlers(nil)), "GET", "/v1/things", map[string]string{"Origin": "https://app.example.test"}, ""); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("nil policy must deny every origin")
	}
}
