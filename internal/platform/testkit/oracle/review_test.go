package oracle

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// One test per review finding (U57-01 to U57-08); each failed on head 384abfa.

func TestNoopHideFails(t *testing.T) { // U57-01
	s := newSt()
	s.hide = func(*st, string) {}
	rep := run1(t, doStatus(404, nil), s.fixture())
	if !rep.Has(KindFixture) || rep.Compared != 0 {
		t.Fatalf("a Hide that creates nothing must fail: %s", rep)
	}
}

func TestRepeatedRunsAreFresh(t *testing.T) { // U57-01
	s := newSt()
	r := &Registry{}
	_ = r.Register(Endpoint{Name: "p", Do: doStatus(404, nil), Fixture: s.fixture()})
	if rep := Run(context.Background(), r, Options{}); rep.Failed() {
		t.Fatal(rep)
	}
	s.obs = func(s *st) Observation {
		o := newSt().obs(s)
		if s.hidden {
			o.Counts["n"]++
		}
		return o
	}
	if rep := Run(context.Background(), r, Options{}); !rep.Has(KindCount) {
		t.Fatalf("second run must compare afresh: %s", rep)
	}
	if s.hidden {
		t.Fatal("the fixture must be reset after the run")
	}
}

func TestPreexistingHiddenFails(t *testing.T) { // U57-01
	f := newSt().fixture()
	f.Reset = func(context.Context) error { return nil }
	f.Exists = func(context.Context, string) (bool, error) { return true, nil }
	if rep := run1(t, doStatus(404, nil), f); !rep.Has(KindFixture) {
		t.Fatal(rep)
	}
}

func TestEveryDimensionMustBeCovered(t *testing.T) { // U57-02
	clear := map[Dimension]func(*Observation){
		DimCounts: func(o *Observation) { o.Counts = nil }, DimGroups: func(o *Observation) { o.Groups = nil }, DimOrder: func(o *Observation) { o.Order = nil },
		DimCursors: func(o *Observation) { o.Cursors = nil }, DimMovedTo: func(o *Observation) { o.MovedTo = nil },
	}
	for d, c := range clear {
		s := newSt()
		base := s.obs
		s.obs = func(x *st) Observation { o := base(x); c(&o); return o }
		if rep := run1(t, doStatus(404, nil), s.fixture()); !rep.Has(KindFixture) {
			t.Errorf("omitted %s accepted", d)
		}
		f := s.fixture()
		f.NotApplicable = map[Dimension]string{d: "endpoint has no " + string(d)}
		if rep := run1(t, doStatus(404, nil), f); rep.Failed() {
			t.Errorf("declared %s rejected: %s", d, rep)
		}
	}
}

func TestObservationIsSnapshotted(t *testing.T) { // U57-03
	shared := newSt().obs(nil)
	mut := map[string]func(){
		"counts": func() { shared.Counts["n"]++ }, "groups": func() { shared.Groups["g"]["a"]++ }, "order": func() { shared.Order[0] = "z" },
		"cursors": func() { shared.Cursors[0] = "z" }, "moved": func() { shared.MovedTo["k"] = "v" },
	}
	for n, m := range mut {
		shared = newSt().obs(nil)
		s := newSt()
		s.obs = func(*st) Observation { return shared }
		s.hide = func(x *st, _ string) { x.hidden = true; m() }
		if rep := run1(t, doStatus(404, nil), s.fixture()); !rep.Failed() {
			t.Errorf("%s: in-place change after capture went unnoticed", n)
		}
	}
}

func TestOnlyNotFoundCounts(t *testing.T) { // U57-04
	for _, c := range []int{0, 200, 403, 500} {
		if rep := run1(t, doStatus(c, nil), newSt().fixture()); !rep.Has(KindStatus) {
			t.Errorf("equal %d accepted", c)
		}
	}
}

func TestHeaders(t *testing.T) { // U57-06, U57-07
	byID := func(name string, hv, av []string) func(Request) http.Header {
		return func(r Request) http.Header {
			if strings.HasSuffix(r.Path, "/h") {
				return http.Header{name: hv}
			}
			return http.Header{name: av}
		}
	}
	cases := map[string]func(Request) http.Header{
		"lowercase": byID("x-policy", []string{"hidden"}, []string{"absent"}), "ratelimit": byID("X-Ratelimit-Remaining", []string{"8"}, []string{"9"}),
		"cost": byID("X-Cost", []string{"2"}, []string{"1"}), "cookie order": byID("Set-Cookie", []string{"a=1", "b=2"}, []string{"b=2", "a=1"}),
	}
	for n, h := range cases {
		if rep := run1(t, doStatus(404, h), newSt().fixture()); !rep.Has(KindHeader) {
			t.Errorf("%s leak missed", n)
		}
	}
	if rep := run1(t, doStatus(404, byID("date", []string{"1"}, []string{"2"})), newSt().fixture()); rep.Failed() {
		t.Fatalf("Date is the only nondeterminism allowed: %s", rep)
	}
	in := http.Header{"Set-Cookie": {"b=2", "a=1"}}
	CompareResponses("e", Response{Header: in}, Response{Header: in})
	if in["Set-Cookie"][0] != "b=2" {
		t.Fatal("input headers must not be reordered")
	}
	two := http.Header{"x-a": {"1"}, "X-A": {"2"}}
	if fs := CompareResponses("e", Response{Status: 404, Header: two}, Response{Status: 404, Header: http.Header{"X-A": {"2", "1"}}}); len(fs) != 0 {
		t.Fatalf("duplicate-case keys merge in sorted key order: %v", fs)
	}
}
