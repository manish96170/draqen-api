package oracle

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// st is a minimal correct system: one count, every dimension observed, a hidden flag that Hide sets and Reset clears.
type st struct {
	hidden bool
	obs    func(st *st) Observation
	hide   func(st *st, id string)
}

func (s *st) fixture() *Fixture {
	return &Fixture{
		Op: Request{Method: "GET", Path: "/a/{id}", Header: http.Header{"Authorization": {"actor"}}}, HiddenID: "h", AbsentID: "x",
		Reset:   func(context.Context) error { s.hidden = false; return nil },
		Hide:    func(_ context.Context, id string) error { s.hide(s, id); return nil },
		Exists:  func(_ context.Context, id string) (bool, error) { return id == "h" && s.hidden, nil },
		Observe: func(context.Context) (Observation, error) { return s.obs(s), nil },
	}
}

func newSt() *st {
	return &st{hide: func(s *st, id string) { s.hidden = id == "h" }, obs: func(*st) Observation {
		return Observation{Counts: map[string]int{"n": 1}, Groups: map[string]map[string]int{"g": {"a": 1}}, Order: []string{"a"}, Cursors: []string{"c"}, MovedTo: map[string]string{}}
	}}
}

func doStatus(status int, h func(Request) http.Header) Doer {
	return func(_ context.Context, r Request) (Response, error) {
		var hd http.Header
		if h != nil {
			hd = h(r)
		}
		return Response{Status: status, Header: hd, Body: []byte("x")}, nil
	}
}

func run1(t *testing.T, do Doer, f *Fixture) Report {
	t.Helper()
	r := &Registry{}
	if err := r.Register(Endpoint{Name: "p", Do: do, Fixture: f}); err != nil {
		t.Fatal(err)
	}
	return Run(context.Background(), r, Options{})
}

func TestBaselinePasses(t *testing.T) {
	if rep := run1(t, doStatus(404, nil), newSt().fixture()); rep.Failed() || rep.Compared != 1 {
		t.Fatal(rep)
	}
}

func TestRegisterRefusals(t *testing.T) {
	do := doStatus(404, nil)
	mut := map[string]func(f *Fixture){
		"noreset": func(f *Fixture) { f.Reset = nil }, "nohide": func(f *Fixture) { f.Hide = nil }, "noexists": func(f *Fixture) { f.Exists = nil },
		"allexempt": func(f *Fixture) {
			f.NotApplicable = map[Dimension]string{DimCounts: "r", DimGroups: "r", DimOrder: "r", DimCursors: "r", DimMovedTo: "r"}
		},
		"noplaceholder": func(f *Fixture) { f.Op.Path = "/a/b" }, "sameid": func(f *Fixture) { f.AbsentID = f.HiddenID }, "nomethod": func(f *Fixture) { f.Op.Method = "" },
		"naNoReason": func(f *Fixture) { f.NotApplicable = map[Dimension]string{DimOrder: ""} }, "naUnknown": func(f *Fixture) { f.NotApplicable = map[Dimension]string{"x": "r"} },
	}
	for n, m := range mut {
		f := newSt().fixture()
		m(f)
		if err := (&Registry{}).Register(Endpoint{Name: "a", Do: do, Fixture: f}); err == nil {
			t.Errorf("%s: registration must be refused", n)
		}
	}
	r := &Registry{}
	_ = r.Register(Endpoint{Name: "a", Do: do, Fixture: newSt().fixture()})
	if r.Register(Endpoint{Name: "a", Do: do, Fixture: newSt().fixture()}) == nil || r.Register(Endpoint{Name: "b", Do: do}) == nil || r.Register(Endpoint{Do: do, Fixture: newSt().fixture()}) == nil {
		t.Error("duplicate, missing fixture and missing name must be refused")
	}
}

func TestRequestsDifferOnlyInTheID(t *testing.T) {
	f := newSt().fixture()
	f.Op.Body = []byte(`{"id":"{id}"}`)
	h, a := f.requests()
	if h.Path != "/a/h" || a.Path != "/a/x" || string(h.Body) != `{"id":"h"}` || h.Header.Get("Authorization") != a.Header.Get("Authorization") || h.Method != a.Method {
		t.Fatalf("%v %v", h, a)
	}
}

func TestTimingClassBoundary(t *testing.T) {
	ms := time.Millisecond
	if len(CompareTiming("e", 2*ms, 5*ms, true)) != 0 {
		t.Fatal("adjacent classes are tolerated")
	}
	if fs := CompareTiming("e", 1*ms, 8*ms, true); len(fs) != 1 || fs[0].Soft {
		t.Fatal(fs)
	}
	if fs := CompareTiming("e", 1*ms, 8*ms, false); len(fs) != 1 || !fs[0].Soft {
		t.Fatal(fs)
	}
}
