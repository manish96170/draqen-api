//go:build dbtest

package authzcache_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const override = "security.level.override"

// gateSettings answers security.admins_see_all from adminsSeeAll and every other key as false.
type gateSettings struct {
	settings.Service
	adminsSeeAll *atomic.Bool
}

func (g gateSettings) Resolve(_ context.Context, _ db.Querier, _ uuid.UUID, k settings.Key, _ settings.Context) (settings.Resolved, error) {
	on := k == "security.admins_see_all" && g.adminsSeeAll.Load()
	return settings.Resolved{Key: k, Value: json.RawMessage(map[bool]string{true: "true", false: "false"}[on])}, nil
}

func catalogue() authz.MapRegistry {
	all := []string{"internal", "customer", "guest"}
	return authz.MapRegistry{
		"issue.read":   {ID: "issue.read", MemberTypes: all, APIScope: "read", Entitlement: "core", Audit: "none"},
		"issue.update": {ID: "issue.update", MemberTypes: []string{"internal", "customer"}, APIScope: "write", Entitlement: "core", Audit: "none"},
		override: {ID: override, MemberTypes: []string{"internal"}, APIScope: "admin", Entitlement: "core", Audit: "security",
			Conditional: authz.ConditionalGate{Setting: "security.admins_see_all", OwnerAlways: true}},
	}
}

func (r *rig) can(t testing.TB, ws uuid.UUID, tag, mt, atom string, on *atomic.Bool) authz.Decision {
	t.Helper()
	az := authz.New(authz.Deps{Snapshots: r.l, Entitlements: &testkit.Entitlements{Keys: map[string]bool{"core": true}}, Settings: gateSettings{adminsSeeAll: on},
		Clock: clock.System(), Registry: catalogue(), Auditor: &testkit.AuditSink{}})
	var d authz.Decision
	user := idOf(ws, tag)
	err := r.dbh.Read(actorCtx(ws, user, mt), func(ctx context.Context, _ db.Querier) error {
		var err error
		d, err = az.Can(ctx, reqctx.Actor{WorkspaceID: ws, UserID: user, MemberType: reqctx.MemberType(mt), ActorType: "user"}, atom, authz.Scope{})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// F00-U90 and F00-U92 end to end: the real loader sets IsOwner, the engine honours the Owner exception of the conditional gate.
func TestOwnerExceptionThroughCanWithTheRealLoader(t *testing.T) {
	r := newRig(t, nil)
	off, on := &atomic.Bool{}, &atomic.Bool{}
	on.Store(true)
	for _, c := range []struct {
		name, tag string
		setting   *atomic.Bool
		allow     bool
		reason    string
		exception bool
	}{
		{"owner, setting on", "own", on, true, "ok", false},
		{"owner, setting off", "own", off, true, "ok", true},
		{"admin, setting on", "adm", on, true, "ok", false},
		{"admin, setting off", "adm", off, false, "setting_disabled", false},
		{"developer without the atom", "dev", on, false, "no_grant", false},
		{"suspended member", "sus", on, false, "user_suspended", false},
	} {
		d := r.can(t, wsA, c.tag, "internal", override, c.setting)
		if d.Allow != c.allow || d.Reason != c.reason || d.OwnerException != c.exception {
			t.Errorf("%s: %+v", c.name, d)
		}
	}
}

func TestCeilingGroupGrantsAndExpiryThroughCan(t *testing.T) {
	r := newRig(t, nil)
	on := &atomic.Bool{}
	on.Store(true)
	for _, c := range []struct {
		name, tag, mt, atom, reason string
		allow                       bool
	}{
		{"customer cannot hold an internal atom", "cus", "customer", override, "member_type_ceiling", false},
		{"customer reads", "cus", "customer", "issue.read", "ok", true},
		{"developer cannot update", "dev", "internal", "issue.update", "no_grant", false},
		{"group member updates through the group's role", "grp", "internal", "issue.update", "ok", true},
		{"live direct assignment updates", "exp", "internal", "issue.update", "ok", true},
		{"expired assignment does not grant the admin atom", "exp", "internal", override, "no_grant", false},
		{"archived group does not grant the admin atom", "grp", "internal", override, "no_grant", false},
	} {
		d := r.can(t, wsA, c.tag, c.mt, c.atom, on)
		if d.Allow != c.allow || d.Reason != c.reason {
			t.Errorf("%s: %+v", c.name, d)
		}
	}
}

func TestEngineNeverSeesTheOtherWorkspace(t *testing.T) {
	r := newRig(t, nil)
	on := &atomic.Bool{}
	on.Store(true)
	if d := r.can(t, wsB, "own", "internal", override, on); !d.Allow {
		t.Fatalf("owner of B: %+v", d)
	}
	var az authz.Authorizer = authz.New(authz.Deps{Snapshots: r.l, Entitlements: &testkit.Entitlements{Keys: map[string]bool{"core": true}}, Settings: gateSettings{adminsSeeAll: on},
		Clock: clock.System(), Registry: catalogue(), Auditor: &testkit.AuditSink{}})
	foreign := reqctx.Actor{WorkspaceID: wsA, UserID: idOf(wsB, "own"), MemberType: "internal", ActorType: "user"}
	err := r.dbh.Read(actorCtx(wsA, idOf(wsA, "own"), "internal"), func(ctx context.Context, _ db.Querier) error {
		d, err := az.Can(ctx, foreign, override, authz.Scope{})
		if err == nil && d.Allow {
			t.Errorf("a user of workspace B was allowed in workspace A: %+v", d)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
