package fields_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var actor = reqctx.Actor{WorkspaceID: ws, UserID: ws, MemberType: "internal"}
var bg = db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws})

func svc(t *testing.T, m *mem, g *gate) *fields.Service {
	t.Helper()
	s, err := fields.New(fields.Deps{Authz: g, Store: m, Bump: m, Emit: m, Limits: m, Cursors: sealer{}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func name() map[string]string { return map[string]string{"en": "X"} }

func TestNilDepsRejected(t *testing.T) {
	if _, err := fields.New(fields.Deps{}); err == nil {
		t.Fatal("nil deps")
	}
}

func TestCreateRulesAndEpoch(t *testing.T) {
	m, g := newMem(), &gate{}
	s := svc(t, m, g)
	d, err := s.Create(bg, nil, actor, fields.CreateInput{Key: "env", Type: "select", NameI18n: name(), Options: []fields.OptionInput{{Key: "prod", LabelI18n: name()}}})
	if err != nil || len(d.Options) != 1 || m.bumps != 1 || len(m.events) != 1 {
		t.Fatalf("%v %+v bumps %d events %v", err, d, m.bumps, m.events)
	}
	bad := []fields.CreateInput{
		{Key: "title", Type: "text", NameI18n: name()}, // built-in key
		{Key: "Env", Type: "text", NameI18n: name()},
		{Key: "env", Type: "text", NameI18n: name()}, // taken
		{Key: "a1", Type: "url", NameI18n: name()},   // not a launch type
		{Key: "a2", Type: "text", NameI18n: name(), IsRoleField: true},
		{Key: "a3", Type: "text", NameI18n: name(), Options: []fields.OptionInput{{Key: "x", LabelI18n: name()}}},
		{Key: "a4", Type: "text"},
	}
	for _, in := range bad {
		if _, err := s.Create(bg, nil, actor, in); err == nil {
			t.Errorf("%+v accepted", in)
		}
	}
}

func TestRoleFieldNeedsRoleAtom(t *testing.T) {
	m, g := newMem(), &gate{deny: map[string]bool{fields.AtomRole: true}}
	s := svc(t, m, g)
	if _, err := s.Create(bg, nil, actor, fields.CreateInput{Key: "dev", Type: "user", IsRoleField: true, NameI18n: name()}); err == nil {
		t.Fatal("role field without role_field.manage")
	}
	if len(m.defs) != 0 || m.bumps != 0 {
		t.Fatal("wrote before authz")
	}
	if _, err := s.Create(bg, nil, actor, fields.CreateInput{Key: "plain", Type: "user", NameI18n: name()}); err != nil {
		t.Fatal(err)
	}
}

func TestLimit200(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{})
	for i := 0; i < fields.MaxPerWS; i++ {
		if _, err := s.Create(bg, nil, actor, fields.CreateInput{Key: fmt.Sprintf("f%03d", i), Type: "text", NameI18n: name()}); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := s.Create(bg, nil, actor, fields.CreateInput{Key: "over", Type: "text", NameI18n: name()}); err == nil {
		t.Fatal("201st field accepted")
	}
}

func TestOptionsReplaceArchivesOmitted(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{})
	d, _ := s.Create(bg, nil, actor, fields.CreateInput{Key: "env", Type: "select", NameI18n: name(),
		Options: []fields.OptionInput{{Key: "a", LabelI18n: name()}, {Key: "b", LabelI18n: name()}}})
	idA := d.Options[0].ID
	got, err := s.PutOptions(bg, nil, actor, *d.ID, d.Version, []fields.OptionInput{{ID: &idA, Key: "a", LabelI18n: name()}, {Key: "c", LabelI18n: name()}})
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]bool{}
	for _, o := range got.Options {
		state[o.Key] = o.ArchivedAt != nil
	}
	if len(state) != 3 || state["a"] || !state["b"] || state["c"] {
		t.Fatalf("%v", state)
	}
	if got.Options[0].ID != idA {
		t.Fatal("id not stable")
	}
	if _, err = s.PutOptions(bg, nil, actor, *d.ID, d.Version, nil); err == nil {
		t.Fatal("stale version accepted")
	}
	if _, err = s.PutOptions(bg, nil, actor, *d.ID, got.Version, []fields.OptionInput{{ID: &idA, Key: "zz", LabelI18n: name()}}); err == nil {
		t.Fatal("option key change accepted")
	}
}

func TestArchiveLockedAndRestore(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{})
	d, _ := s.Create(bg, nil, actor, fields.CreateInput{Key: "k1", Type: "text", NameI18n: name()})
	m.locked[*d.ID] = true
	if _, err := s.Archive(bg, nil, actor, *d.ID); err == nil {
		t.Fatal("archive of a locked field")
	}
	delete(m.locked, *d.ID)
	b := m.bumps
	a, err := s.Archive(bg, nil, actor, *d.ID)
	if err != nil || !a.Archived || m.bumps != b+1 {
		t.Fatal(err)
	}
	if again, _ := s.Archive(bg, nil, actor, *d.ID); !again.Archived || len(m.events) != 2 {
		t.Fatal("second archive bumped")
	}
	if r, err := s.Restore(bg, nil, actor, *d.ID); err != nil || r.Archived {
		t.Fatal(err)
	}
}

func TestPatchVersionAndTypeConfig(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{})
	d, _ := s.Create(bg, nil, actor, fields.CreateInput{Key: "k1", Type: "text", NameI18n: name()})
	if _, err := s.Patch(bg, nil, actor, *d.ID, fields.PatchInput{ExpectedVersion: 9}); err == nil {
		t.Fatal("stale")
	}
	if _, err := s.Patch(bg, nil, actor, *d.ID, fields.PatchInput{ExpectedVersion: 1, TypeConfig: json.RawMessage(`{"number":{}}`)}); err == nil {
		t.Fatal("foreign block")
	}
	p, err := s.Patch(bg, nil, actor, *d.ID, fields.PatchInput{ExpectedVersion: 1, TypeConfig: json.RawMessage(`{"text":{"max_length":50}}`)})
	if err != nil || p.Version != 2 {
		t.Fatal(err)
	}
}
