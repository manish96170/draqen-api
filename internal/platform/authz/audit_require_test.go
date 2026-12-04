package authz_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestDeniedSecurityAtomIsAudited(t *testing.T) {
	w, act := devWorld()
	a := &fakeAudit{}
	e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Auditor = a })
	for _, atom := range []string{"issue.delete", "role.manage"} {
		if d, err := e.Can(txCtx(user, epA), act, atom, authz.Scope{}); err != nil || d.Allow {
			t.Fatalf("%s: %+v %v", atom, d, err)
		}
	}
	if len(a.rows) != 2 || a.rows[0]["atom"] != "issue.delete" || a.rows[0]["reason"] != "no_grant" || a.rows[0]["user_id"] != user.String() {
		t.Fatalf("audit rows %+v", a.rows)
	}
	_, _ = e.Can(txCtx(user, epA), act, "rule.manage.team", authz.Scope{}) // audit level log: not audited
	_, _ = e.Can(txCtx(user, epA), act, "issue.update", authz.Scope{})     // allowed: not audited
	if len(a.rows) != 2 {
		t.Fatalf("only denied security atoms are audited: %d rows", len(a.rows))
	}
}

func TestAuditFailureAndMissingAuditorFailLoudly(t *testing.T) {
	w, act := devWorld()
	boom := errors.New("audit store down")
	e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Auditor = &fakeAudit{err: boom} })
	if d, err := e.Can(txCtx(user, epA), act, "issue.delete", authz.Scope{}); !errors.Is(err, boom) || d.Allow {
		t.Fatalf("%+v %v", d, err)
	}
	e = newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Auditor = nil })
	if d, err := e.Can(txCtx(user, epA), act, "issue.delete", authz.Scope{}); !errors.Is(err, authz.ErrNoAuditor) || d.Allow {
		t.Fatalf("%+v %v", d, err)
	}
	if err := e.Require(txCtx(user, epA), act, "issue.delete", authz.Scope{}, true); !errors.Is(err, authz.ErrNoAuditor) {
		t.Fatalf("Require must not turn an audit failure into a plain 404: %v", err)
	}
}

type rendered struct{ kind, arg string }

type fakeRender struct{ out *rendered }

func (f fakeRender) set(k, a string) error { *f.out = rendered{k, a}; return errors.New(k) }

func (f fakeRender) NotFound() error                         { return f.set("notfound", "") }
func (f fakeRender) Forbidden(authz.Decision) error          { return f.set("forbidden", "") }
func (f fakeRender) ForbiddenExplained(authz.Decision) error { return f.set("explained", "") }
func (f fakeRender) EntitlementRequired(feat string) error   { return f.set("entitlement", feat) }
func (f fakeRender) SettingDisabled(setting string) error    { return f.set("setting", setting) }

func TestRequireRendering(t *testing.T) {
	var got rendered
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Errors = fakeRender{&got} })
	ctx := txCtx(user, epA)
	if err := e.Require(ctx, act, "issue.update", authz.Scope{}, true); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		atom string
		hide bool
		want rendered
	}{
		{"issue.delete", true, rendered{"notfound", ""}},
		{"issue.delete", false, rendered{"explained", ""}},
		{"role.manage", false, rendered{"explained", ""}},
	}
	for _, c := range cases {
		got = rendered{}
		if err := e.Require(ctx, act, c.atom, authz.Scope{}, c.hide); err == nil || got != c.want {
			t.Errorf("%+v: %v %+v", c, err, got)
		}
	}
	w.entOff["custom_roles"] = true
	e.Invalidate(wsID)
	if _ = e.Require(ctx, act, "role.manage", authz.Scope{}, false); got != (rendered{"entitlement", "custom_roles"}) {
		t.Errorf("%+v", got)
	}
	w.settingOff = true
	lead := actorSnap(user, rLead, "internal")
	w.actors[user] = lead
	e.InvalidateActor(wsID, user)
	if _ = e.Require(ctx, act, "rule.manage.team", authz.Scope{}, false); got != (rendered{"setting", "rules.leads_can_manage"}) {
		t.Errorf("%+v", got)
	}
	w.actors[user] = actorSnap(user, rView, "internal") // no authz.explain.self: generic 403, no why
	e.InvalidateActor(wsID, user)
	if _ = e.Require(ctx, act, "issue.update", authz.Scope{}, false); got != (rendered{"forbidden", ""}) {
		t.Errorf("a viewer must not get extensions.why: %+v", got)
	}
}

func TestRequireWithoutRendererStillDenies(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if err := e.Require(txCtx(user, epA), act, "issue.delete", authz.Scope{}, false); !errors.Is(err, authz.ErrNoRenderer) {
		t.Fatalf("%v", err)
	}
}

func TestAuditDetailsCarryNoSnapshotData(t *testing.T) {
	w, act := devWorld()
	a := &fakeAudit{}
	e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Auditor = a })
	_, _ = e.Can(txCtx(user, epA), act, "issue.delete", authz.Scope{TeamID: uuid.New(), Attrs: authz.Attrs{StatusCategory: "marker-secret"}})
	for k, v := range a.rows[0] {
		if s, ok := v.(string); ok && s == "marker-secret" {
			t.Fatalf("detail %q leaks the resource attributes", k)
		}
	}
	if len(a.rows[0]) != 8 {
		t.Fatalf("closed detail keys: %v", a.rows[0])
	}
}
