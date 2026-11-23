package router

import (
	"strconv"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

type body struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

func newReq(payload string) *Request {
	hr := newRequest("POST", "/x", strings.NewReader(payload))
	hr.Header.Set("Content-Type", "application/json; charset=utf-8")
	return &Request{Request: hr, Route: &Route{BodyLimit: 200}}
}

func bind(t *testing.T, payload string) (body, error) {
	t.Helper()
	var b body
	return b, newReq(payload).Bind(&b)
}

func code(err error) string {
	if e, ok := err.(*apperr.Error); ok && len(e.Fields) > 0 {
		return e.Fields[0].Code + ":" + e.Fields[0].Path
	}
	return "?"
}

func TestBind(t *testing.T) {
	if b, err := bind(t, `{"name":"a","n":2}`); err != nil || b.Name != "a" || b.N != 2 {
		t.Fatalf("valid: %v %v", b, err)
	}
	cases := map[string]string{
		``:                           "body_required:",
		`{"name":"a","x":1}`:         "unknown_field:x",
		`{"n":"two"}`:                "invalid_type:n",
		`{"name":`:                   "invalid_json:",
		`{"name":"a"}{"name":"b"}`:   "trailing_data:",
		strings.Repeat("[", 65) + "": "too_deep:",
		strings.Repeat("x", 201):     "body_too_large:",
	}
	for in, want := range cases {
		if _, err := bind(t, in); code(err) != want {
			t.Errorf("%.30q: got %v (%s) want %s", in, err, code(err), want)
		}
	}
	deep := strings.Repeat(`{"name":`, 63) + `"a"` + strings.Repeat("}", 63)
	if tooDeep([]byte(deep)) || !tooDeep([]byte(strings.Repeat("[", 65))) || tooDeep([]byte(`{"s":"[[[[[[`+strings.Repeat("[", 80)+`"}`)) {
		t.Fatal("depth limit is 64 and brackets inside strings do not count")
	}
}

func TestBind413Status(t *testing.T) {
	_, err := bind(t, strings.Repeat("x", 201))
	if e := err.(*apperr.Error); e.Status != 413 || e.Code != apperr.CodeValidationFailed {
		t.Fatalf("%+v", e)
	}
}

func TestExpectedVersion(t *testing.T) {
	cases := map[string]string{`{"expected_version":3}`: "3", `{"expected_version":0}`: "0", `{}`: "nil", ``: "nil",
		`{"expected_version":-1}`: "err", `{"expected_version":1.5}`: "err", `{"expected_version":"3"}`: "err", `{"expected_version":null}`: "err", `[1]`: "err"}
	for in, want := range cases {
		r := newReq(in)
		v, err := r.ExpectedVersion()
		got := "nil"
		if err != nil {
			got = "err"
		} else if v != nil {
			got = strconv.Itoa(*v)
		}
		if got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	r := newReq(`{"expected_version":3,"name":"a"}`)
	var b struct {
		Name string `json:"name"`
		V    int    `json:"expected_version"`
	}
	if _, err := r.ExpectedVersion(); err != nil || r.Bind(&b) != nil || b.Name != "a" || b.V != 3 {
		t.Fatalf("body must stay readable after ExpectedVersion: %v %+v", err, b)
	}
}
