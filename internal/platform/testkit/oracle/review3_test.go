package oracle

import (
	"context"
	"net/http"
	"testing"
)

// Round 2 (U57-R2-01 to U57-R2-05); each failed on head dc4dd6c.

func TestWrongHiddenIDFails(t *testing.T) { // R2-01
	s := newSt()
	f := s.fixture()
	f.HiddenID = "unrelated"
	f.Hide = func(context.Context, string) error { s.hidden = true; return nil }
	if rep := run1(t, doStatus(404, nil), f); !rep.Has(KindFixture) || rep.Compared != 0 {
		t.Fatalf("a hidden id the fixture never created must fail: %s", rep)
	}
}

func TestRegisteredFixtureIsFrozen(t *testing.T) { // R2-02
	f := newSt().fixture()
	r := &Registry{}
	if err := r.Register(Endpoint{Name: "p", Do: doStatus(404, nil), Fixture: f}); err != nil {
		t.Fatal(err)
	}
	f.AbsentID, f.Reset, f.Hide, f.Exists, f.Observe = f.HiddenID, nil, nil, nil, nil
	f.Op.Header.Set("Authorization", "other")
	f.NotApplicable = map[Dimension]string{DimOrder: "r"}
	var rep Report
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("Run panicked on a frozen fixture: %v", p)
			}
		}()
		rep = Run(context.Background(), r, Options{})
	}()
	if rep.Failed() || rep.Compared != 1 {
		t.Fatalf("later changes by the caller must not reach the registered fixture: %s", rep)
	}
}

func TestResourceMustSurviveTheComparison(t *testing.T) { // R2-03
	s := newSt()
	n := 0
	s.obs = func(x *st) Observation {
		n++
		if n == 2 {
			x.hidden = false
		}
		return newSt().obs(x)
	}
	sent := 0
	counting := func(c context.Context, r Request) (Response, error) { sent++; return doStatus(404, nil)(c, r) }
	if rep := run1(t, counting, s.fixture()); !rep.Has(KindFixture) || rep.Compared != 0 || sent != 0 {
		t.Fatalf("observation side effect must stop the run before the first request (sent %d): %s", sent, rep)
	}
	s = newSt()
	calls := 0
	do := func(context.Context, Request) (Response, error) {
		if calls++; calls == 3 {
			s.hidden = false
		}
		return Response{Status: 404, Body: []byte("x")}, nil
	}
	if rep := run1(t, do, s.fixture()); !rep.Has(KindFixture) || rep.Compared != 0 {
		t.Fatalf("a request that removes the hidden resource must fail the run: %s", rep)
	}
}

func TestResponsesAreCopiedBeforeTheNextCall(t *testing.T) { // R2-04
	buf, hd := []byte("x"), http.Header{}
	do := func(_ context.Context, r Request) (Response, error) {
		v := "absent"
		if r.Path == "/a/h" {
			v = "hidden"
		}
		buf = append(buf[:0], v...)
		hd["X-Policy"] = []string{v}
		return Response{Status: 404, Body: buf, Header: hd}, nil
	}
	if rep := run1(t, do, newSt().fixture()); !rep.Has(KindBody) || !rep.Has(KindHeader) {
		t.Fatalf("shared body and header buffers must still show the difference: %s", rep)
	}
}

func TestRequestsAreCopiedForTheDoer(t *testing.T) { // R2-04
	do := func(_ context.Context, r Request) (Response, error) {
		r.Header.Set("Authorization", "mutated")
		return Response{Status: 404, Body: []byte("x")}, nil
	}
	f := newSt().fixture()
	rep := run1(t, do, f)
	if f.Op.Header.Get("Authorization") != "actor" || rep.Failed() {
		t.Fatalf("the Doer must get a copy of the request: %s", rep)
	}
}

func TestAllDimensionsExemptFails(t *testing.T) { // R2-05
	s := newSt()
	s.obs = func(*st) Observation { return Observation{} }
	f := s.fixture()
	f.NotApplicable = map[Dimension]string{}
	for _, d := range dimensions {
		f.NotApplicable[d] = "not applicable"
	}
	if err := (&Registry{}).Register(Endpoint{Name: "p", Do: doStatus(404, nil), Fixture: f}); err == nil {
		t.Fatal("a fixture that observes nothing must be refused")
	}
}
