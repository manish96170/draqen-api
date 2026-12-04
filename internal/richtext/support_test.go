package richtext

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	u1 = "11111111-1111-4111-8111-111111111111"
	u2 = "22222222-2222-4222-8222-222222222222"
	u3 = "33333333-3333-4333-8333-333333333333"
	u4 = "44444444-4444-4444-8444-444444444444"
)

func env(doc string) []byte { return []byte(`{"schema":1,"doc":` + doc + `}`) }

func docOf(blocks ...string) string {
	return `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`
}

func para(inner ...string) string {
	return `{"type":"paragraph","content":[` + strings.Join(inner, ",") + `]}`
}

func txt(s string) string {
	b, _ := json.Marshal(s)
	return `{"type":"text","text":` + string(b) + `}`
}

func link(href string) string {
	b, _ := json.Marshal(href)
	return `{"type":"text","text":"a","marks":[{"type":"link","attrs":{"href":` + string(b) + `}}]}`
}

func run(t *testing.T, p Profile, in []byte) (Derived, error) {
	t.Helper()
	return Normalize(in, Options{Profile: p})
}

func wantErr(t *testing.T, err error, code, path string) {
	t.Helper()
	var ve ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want ValidationError %s, got %v", code, err)
	}
	if ve.Code != code {
		t.Fatalf("code = %s at %s, want %s", ve.Code, ve.Path, code)
	}
	if path != "" && ve.Path != path {
		t.Fatalf("path = %s, want %s", ve.Path, path)
	}
}

func nested(open, mid, closer string, n int) string {
	return strings.Repeat(open, n) + mid + strings.Repeat(closer, n)
}
