package migrate

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
)

func TestSemver(t *testing.T) {
	for _, ok := range []string{"0.0.0", "1.4.0", "10.20.30"} {
		if _, err := ParseSemver(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1.4", "v1.4.0", "1.4.0-rc1", "1.04.0", "1.4.x", "-1.0.0", "1.2.3.4"} {
		if _, err := ParseSemver(bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
}

func contractTree() fstest.MapFS {
	m := baseTree()
	m["issues/20260501000000_drop.contract.sql"] = &fstest.MapFile{Data: []byte("-- +module: issues\n-- +phase: contract\n-- +depends: issues@20260301000000\n-- +goose Up\nDROP TABLE issues_t;\n")}
	return m
}

func TestContractGate(t *testing.T) {
	cases := []struct {
		name     string
		contract bool
		target   string // release applying the contract file
		rels     map[string]string
		wantErr  bool
		wantN    int
	}{
		{"flag off skips the file", false, "1.2.0", nil, false, 0},
		{"unknown target release", true, "1.2.0", map[string]string{}, true, 0},
		{"min equals expand release", true, "1.2.0", map[string]string{"1.2.0": "1.0.0"}, true, 0},
		{"min older than expand release", true, "1.2.0", map[string]string{"1.2.0": "0.9.0"}, true, 0},
		{"min newer than expand release", true, "1.2.0", map[string]string{"1.2.0": "1.1.0"}, false, 1},
		{"malformed min", true, "1.2.0", map[string]string{"1.2.0": "latest"}, true, 0},
	}
	for _, c := range cases {
		st := newFake()
		if _, err := newRunner(t, st, Options{Release: "1.0.0"}).Up(context.Background()); err != nil {
			t.Fatal(err)
		}
		st.rels = c.rels
		r, err := New(st, contractTree(), Options{Release: c.target, Contract: c.contract})
		if err != nil {
			t.Fatal(err)
		}
		done, err := r.Up(context.Background())
		if (err != nil) != c.wantErr || len(done) != c.wantN || c.wantErr && !errors.Is(err, ErrGate) {
			t.Errorf("%s: done=%d err=%v", c.name, len(done), err)
		}
	}
}

func TestContractRefusedLeavesDatabaseUntouched(t *testing.T) {
	st := newFake()
	r, _ := New(st, contractTree(), Options{Release: "1.0.0", Contract: true})
	st.rels = map[string]string{}
	if _, err := r.Up(context.Background()); !errors.Is(err, ErrGate) || len(st.calls) != 0 {
		t.Fatalf("the gate must refuse before the first apply (expand and contract pending together): %v %v", err, st.calls)
	}
}

func TestDownRevertsNewestAndRefusesWithoutDownSection(t *testing.T) {
	tr := baseTree()
	tr["issues/20260401000000_x.sql"] = &fstest.MapFile{Data: []byte("-- +module: issues\n-- +phase: expand\n-- +goose Up\nCREATE TABLE x (id int);\n-- +goose Down\nDROP TABLE x;\n")}
	st := newFake()
	r, _ := New(st, tr, Options{Release: "1.0.0"})
	if _, err := r.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Down(context.Background(), 0); err == nil {
		t.Error("0 steps must fail")
	}
	if got, err := r.Down(context.Background(), 1); err != nil || len(got) != 1 || got[0].Version != 20260401000000 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := r.Down(context.Background(), 1); !errors.Is(err, ErrNoDown) {
		t.Fatalf("a file without Down must refuse: %v", err)
	}
}
