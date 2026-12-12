package migrate

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/fstest"
)

func guardTree() fstest.MapFS {
	m := contractTree()
	m["issues/20260601000000_more.sql"] = &fstest.MapFile{Data: []byte(up("issues", "expand", ""))}
	return m
}

func guard(t *testing.T, st *fakeStore, tree fstest.MapFS, release string) (ContractReport, error) {
	t.Helper()
	r, err := New(st, tree, Options{Release: release})
	if err != nil {
		t.Fatal(err)
	}
	return r.CheckContract(context.Background())
}

func applyBase(t *testing.T, st *fakeStore) {
	t.Helper()
	if _, err := newRunner(t, st, Options{Release: "1.0.0"}).Up(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestContractGuardAllowAndRefusalPaths(t *testing.T) {
	cases := []struct {
		name    string
		rels    map[string]string
		release string
		allowed bool
		code    string
	}{
		{"min newer than the expand release", map[string]string{"1.2.0": "1.1.0"}, "1.2.0", true, ""},
		{"min equals the expand release", map[string]string{"1.2.0": "1.0.0"}, "1.2.0", false, GateExpandTooRecent},
		{"min older than the expand release", map[string]string{"1.2.0": "0.9.0"}, "1.2.0", false, GateExpandTooRecent},
		{"release not deployed", map[string]string{}, "1.2.0", false, GateReleaseUnknown},
		{"malformed min", map[string]string{"1.2.0": "latest"}, "1.2.0", false, GateReleaseInvalid},
	}
	for _, c := range cases {
		st := newFake()
		applyBase(t, st)
		st.rels = c.rels
		rep, err := guard(t, st, contractTree(), c.release)
		if err != nil || rep.Allowed != c.allowed || len(rep.Files) != 1 || rep.Files[0].Code != c.code {
			t.Errorf("%s: %+v %v", c.name, rep, err)
		}
		if !c.allowed && rep.Code != CodeContractBlocked {
			t.Errorf("%s: report code %q", c.name, rep.Code)
		}
	}
}

func TestContractGuardBlocksAContractFileWhoseExpandIsStillPending(t *testing.T) {
	st := newFake()
	if _, err := newRunner(t, st, Options{Release: "1.0.0"}).Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	tree := contractTree()
	tree["issues/20260401000000_new.sql"] = &fstest.MapFile{Data: []byte(up("issues", "expand", ""))}
	tree["issues/20260502000000_use.contract.sql"] = &fstest.MapFile{Data: []byte("-- +module: issues\n-- +phase: contract\n-- +depends: issues@20260401000000\n-- +goose Up\nDROP TABLE issues_t;\n")}
	st.rels = map[string]string{"1.2.0": "1.1.0"}
	rep, err := guard(t, st, tree, "1.2.0")
	if err != nil || rep.Allowed || len(rep.Files) != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	var blocked []int64
	for _, f := range rep.Files {
		if !f.Allowed {
			blocked = append(blocked, f.Version)
			if f.Code != GateExpandNotApplied {
				t.Errorf("code %q", f.Code)
			}
		}
	}
	if !slices.Equal(blocked, []int64{20260502000000}) {
		t.Fatalf("blocked %v", blocked)
	}
}

func TestContractGuardChangesNothingAndTakesNoLock(t *testing.T) {
	st := newFake()
	applyBase(t, st)
	before := len(st.calls)
	st.rels = map[string]string{"1.2.0": "1.1.0"}
	if _, err := guard(t, st, contractTree(), "1.2.0"); err != nil {
		t.Fatal(err)
	}
	if len(st.calls) != before || len(st.applied) != 4 {
		t.Fatalf("the guard applied something: %v", st.calls[before:])
	}
	if len(st.lk) != 0 {
		t.Fatal("the lock is still held")
	}
}

func TestContractGuardWithNoPendingContractFileAllows(t *testing.T) {
	st := newFake()
	applyBase(t, st)
	rep, err := guard(t, st, baseTree(), "1.2.0")
	if err != nil || !rep.Allowed || len(rep.Files) != 0 || rep.Code != "" {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestContractGuardFailsToDecideOnADirtyLedger(t *testing.T) {
	st := newFake()
	applyBase(t, st)
	st.applied[0].Dirty = true
	if _, err := guard(t, st, contractTree(), "1.2.0"); !errors.Is(err, ErrDirty) {
		t.Fatalf("%v", err)
	}
}
