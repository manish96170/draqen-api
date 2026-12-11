package obs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestRedactStringTable(t *testing.T) {
	const m = "S3CRET-v4lue"
	for _, tc := range []struct{ name, in string }{
		{"dsn", "postgres://app:" + m + "@db.internal:5432/x"},
		{"dsn user only", "postgres://" + m + "@db.internal/x"},
		{"dsn uppercase scheme", "POSTGRES://app:" + m + "@h/x"},
		{"keyword dsn", "host=h user=u password=" + m + " dbname=x"},
		{"keyword quoted", `password="` + m + `"`},
		{"json embedded", `{"password":"` + m + `","a":1}`},
		{"query secret", "GET /cb?code=" + m + "&x=1"},
		{"query url", "https://h/p?access_token=" + m},
		{"bearer", "Authorization: Bearer " + m + m},
		{"basic", "basic " + m + m},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4In0." + m},
		{"vendor key", "key sk_live_" + m + m},
		{"aws key", "AK" + "IAABCDEFGHIJKLMNOP"},
		{"hex", strings.Repeat("ab12", 10)},
		{"mixed case key", "API_KEY: " + m},
		{"api-key dash", "api-key=" + m},
	} {
		got := RedactString(tc.in)
		if strings.Contains(got, m) || strings.Contains(got, "ab12ab12ab12") || strings.Contains(got, "AKIAABCDEFG") ||
			strings.Contains(got, "eyJzdWIi") || strings.Contains(got, "sk_live") {
			t.Errorf("%s: leaked: %q", tc.name, got)
		}
	}
}

func TestRedactStringKeepsOrdinaryText(t *testing.T) {
	for _, s := range []string{"issue created", "/v1/issues/{id}", "11111111-1111-4111-8111-111111111111", "status=200", "duration 12ms"} {
		if got := RedactString(s); got != s {
			t.Errorf("%q changed to %q", s, got)
		}
	}
}

func TestRedactStringTruncates(t *testing.T) {
	got := RedactString(strings.Repeat("a", 10000))
	if len(got) > maxStringLn+20 || !strings.HasSuffix(got, "[truncated]") {
		t.Fatalf("not truncated: %d", len(got))
	}
}

type cyc struct {
	Next *cyc
	Name string
}

type panicky struct{}

func (panicky) Error() string { panic("boom") }

func TestRedactValues(t *testing.T) {
	a := &cyc{Name: "a"}
	a.Next = a
	got := fmt.Sprint(Redact(a))
	if !strings.Contains(got, "[truncated]") {
		t.Fatalf("cycle not cut: %s", got)
	}
	if Redact(panicky{}) != "obs.panicky" {
		t.Fatalf("error must reduce to its type: %v", Redact(panicky{}))
	}
	if Redact(func() {}) != "[unsupported]" || Redact(make(chan int)) != "[unsupported]" {
		t.Fatal("func and chan are unsupported")
	}
	if Redact([]byte("x")) != omitted || Redact(nil) != nil || Redact(5) != 5 {
		t.Fatal("bytes omitted, nil and numbers pass")
	}
	if Redact(fmt.Errorf("w: %w", errors.New("password=zzz"))) != "*fmt.wrapError" {
		t.Fatalf("error chain: %v", Redact(fmt.Errorf("w: %w", errors.New("password=zzz"))))
	}
}

func TestRedactDoesNotAliasInput(t *testing.T) {
	in := map[string]any{"a": []any{"x"}, "password": "p"}
	out := Redact(in).(map[string]any)
	out["a"].([]any)[0] = "changed"
	out["new"] = 1
	if in["a"].([]any)[0] != "x" || in["password"] != "p" || len(in) != 2 {
		t.Fatalf("input mutated: %v", in)
	}
}

func TestRedactCapsItems(t *testing.T) {
	big := make([]int, 500)
	if n := len(Redact(big).([]any)); n != maxItems+1 {
		t.Fatalf("slice not capped: %d", n)
	}
}
