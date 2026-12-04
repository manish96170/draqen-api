package oracle

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func ok() Fixture {
	return Fixture{
		Hidden: Request{Method: "GET", Path: "/a/h"}, Absent: Request{Method: "GET", Path: "/a/x"},
		Hide:    func(context.Context) error { return nil },
		Observe: func(context.Context) (Observation, error) { return Observation{Counts: map[string]int{"n": 1}}, nil },
	}
}

func TestRegisterRefusals(t *testing.T) {
	do := func(context.Context, Request) (Response, error) { return Response{}, nil }
	same, noObs, noReq := ok(), ok(), ok()
	same.Absent = same.Hidden
	noObs.Observe = nil
	noReq.Hidden.Path = ""
	cases := map[string]Endpoint{
		"noname": {Do: do, Fixture: &noReq}, "nodo": {Name: "a", Fixture: &noReq}, "nofixture": {Name: "a", Do: do},
		"identical": {Name: "a", Do: do, Fixture: &same}, "noobserve": {Name: "a", Do: do, Fixture: &noObs}, "norequest": {Name: "a", Do: do, Fixture: &noReq},
	}
	for n, e := range cases {
		if err := (&Registry{}).Register(e); err == nil {
			t.Errorf("%s: registration must be refused", n)
		}
	}
	f := ok()
	r := &Registry{}
	if err := r.Register(Endpoint{Name: "a", Do: do, Fixture: &f}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(Endpoint{Name: "a", Do: do, Fixture: &f}); err == nil {
		t.Error("a duplicate name must be refused")
	}
}

func TestCompareResponses(t *testing.T) {
	base := Response{Status: 404, Header: http.Header{"Content-Type": {"a"}, "Date": {"1"}}, Body: []byte("x")}
	other := Response{Status: 404, Header: http.Header{"Content-Type": {"a"}, "Date": {"2"}, "X-Request-Id": {"r"}}, Body: []byte("x")}
	if fs := CompareResponses("e", base, other, alwaysVolatile); len(fs) != 0 {
		t.Fatalf("volatile headers must be ignored: %v", fs)
	}
	if fs := CompareResponses("e", base, other, nil); len(fs) == 0 {
		t.Fatal("without a volatile list the difference must be found")
	}
	big := Response{Status: 404, Header: base.Header, Body: make([]byte, 300)}
	if fs := CompareResponses("e", base, big, alwaysVolatile); len(fs) != 2 || fs[1].Kind != KindSize {
		t.Fatalf("body and size class expected: %v", fs)
	}
}

func TestTimingClassBoundary(t *testing.T) {
	ms := time.Millisecond
	if fs := CompareTiming("e", 2*ms, 5*ms, true); len(fs) != 0 {
		t.Fatalf("adjacent classes are tolerated: %v", fs)
	}
	if fs := CompareTiming("e", 1*ms, 8*ms, true); len(fs) != 1 || fs[0].Soft {
		t.Fatalf("strict timing failure expected: %v", fs)
	}
	if fs := CompareTiming("e", 1*ms, 8*ms, false); len(fs) != 1 || !fs[0].Soft {
		t.Fatalf("non strict timing is soft: %v", fs)
	}
}
