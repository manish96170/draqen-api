package customers

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type putStore struct {
	Store
	missing bool
}

func (p putStore) MissingIDs(context.Context, db.Querier, uuid.UUID, string, []uuid.UUID) ([]uuid.UUID, error) {
	if p.missing {
		return []uuid.UUID{{1}}, nil
	}
	return nil, nil
}

type putRig struct {
	s       *Service
	actor   reqctx.Actor
	mem     *MemDisplaySettings
	audits  []audit.Entry
	cache   *MemScopeCache
	az      *testkit.Authorizer
	team    uuid.UUID
	checked int
}

func newPutRig(missing bool) *putRig {
	r := &putRig{mem: &MemDisplaySettings{}, cache: &MemScopeCache{}, az: &testkit.Authorizer{}, team: uuid.New()}
	r.actor = reqctx.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), MemberType: "internal", ActorType: "user"}
	r.s = &Service{db: &testkit.DB{As: r.actor}, authz: r.az, store: putStore{missing: missing}, opt: Options{Display: r.mem, Scopes: r.cache}}
	r.s.auditWrite = func(_ context.Context, _ db.Querier, e audit.Entry) error { r.audits = append(r.audits, e); return nil }
	return r
}

func TestPutDisplayWritesAuditOnceInvalidatesAndIsANoOpTheSecondTime(t *testing.T) {
	r := newPutRig(false)
	c := uuid.New()
	r.cache.Put(r.actor.WorkspaceID, c, CustomerScope{Version: 1})
	in := DisplayPatch{Scope: "team", TeamID: &r.team, Values: dvals(map[string]string{KeyShowLabels: `true`})}
	v, err := r.s.PutDisplaySettings(context.Background(), r.actor, in)
	if err != nil || v.Values[KeyShowLabels].Source != DisplaySourceTeam || len(r.audits) != 1 {
		t.Fatalf("%v %+v %d", err, v, len(r.audits))
	}
	a := r.audits[0]
	if a.TargetType != "team" || a.TargetID != r.team || a.Meta["team_id"] != r.team.String() || string(a.Before) != `{"customers.show_labels":null}` || string(a.After) != `{"customers.show_labels":true}` {
		t.Fatalf("audit %+v before %s after %s", a, a.Before, a.After)
	}
	if _, ok := r.cache.Get(r.actor.WorkspaceID, c, 1, ""); ok {
		t.Fatal("the cache survived a committed write")
	}
	r.cache.Put(r.actor.WorkspaceID, c, CustomerScope{Version: 1})
	if _, err = r.s.PutDisplaySettings(context.Background(), r.actor, in); err != nil || len(r.audits) != 1 {
		t.Fatalf("no-op wrote an audit row: %v", err)
	}
	if _, ok := r.cache.Get(r.actor.WorkspaceID, c, 1, ""); !ok {
		t.Fatal("a no-op dropped the cache")
	}
}

func TestPutDisplayAuthorizesBeforeValidatingAndChecksTheTeam(t *testing.T) {
	r := newPutRig(false)
	r.az.DenyAtoms(AtomVisibilityManage)
	bad := DisplayPatch{Scope: "team", TeamID: &r.team, Values: dvals(map[string]string{KeyVisibilityMode: `"own"`})}
	if _, err := r.s.PutDisplaySettings(context.Background(), r.actor, bad); err == nil || appCode(err) != "" {
		t.Fatalf("a denied actor must get the 403, not a validation answer: %v", err)
	}
	if len(r.audits) != 0 {
		t.Fatal("wrote")
	}
	m := newPutRig(true)
	ok := DisplayPatch{Scope: "team", TeamID: &m.team, Values: dvals(map[string]string{KeyShowLabels: `true`})}
	if _, err := m.s.PutDisplaySettings(context.Background(), m.actor, ok); appCode(err) != CodeFilterIDNotFound || len(m.audits) != 0 {
		t.Fatalf("a foreign team: %v", err)
	}
}

func TestPutDisplayWorkspaceScopeAndModeCannotBeCleared(t *testing.T) {
	r := newPutRig(false)
	if _, err := r.s.PutDisplaySettings(context.Background(), r.actor, DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyVisibilityMode: `null`})}); appCode(err) != "invalid" {
		t.Fatalf("null mode is refused by intent: %v", err)
	}
	v, err := r.s.PutDisplaySettings(context.Background(), r.actor, DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyVisibilityMode: `"own"`})})
	if err != nil || v.Scope != "workspace" || r.audits[0].TargetType != "workspace" || r.audits[0].TargetID != r.actor.WorkspaceID {
		t.Fatalf("%v %+v", err, r.audits)
	}
}
