package authz_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const ovr = "security.level.override"

var ovrGate = authz.ConditionalGate{Setting: "security.admins_see_all", OwnerAlways: true}

func ovrRegistry(g authz.ConditionalGate) authz.MapRegistry {
	r := registry()
	r[ovr] = authz.AtomInfo{ID: ovr, MemberTypes: []string{"internal"}, APIScope: "admin", Entitlement: "core", Audit: "security", Conditional: g}
	return r
}

type gateCase struct {
	name       string
	base       uuid.UUID
	mt         string
	owner      bool
	noGrant    bool
	suspended  bool
	gate       authz.ConditionalGate
	settingOff bool
	allow      bool
	reason     string
	exception  bool
	audited    bool
}

func gateCases() []gateCase {
	return []gateCase{
		{name: "owner, setting on", base: rOwner, owner: true, gate: ovrGate, allow: true, reason: "ok"},
		{name: "owner, setting off", base: rOwner, owner: true, gate: ovrGate, settingOff: true, allow: true, reason: "ok", exception: true},
		{name: "admin, setting on", base: rAdmin, gate: ovrGate, allow: true, reason: "ok"},
		{name: "admin, setting off", base: rAdmin, gate: ovrGate, settingOff: true, reason: "setting_disabled"},
		{name: "owner role but loader without the flag, off", base: rOwner, gate: ovrGate, settingOff: true, reason: "setting_disabled"},
		{name: "owner flag but OwnerAlways unset, off", base: rOwner, owner: true, gate: authz.ConditionalGate{Setting: ovrGate.Setting}, settingOff: true, reason: "setting_disabled"},
		{name: "no conditional gate, off (existing behaviour)", base: rAdmin, allow: true, reason: "ok", settingOff: true},
		{name: "no conditional gate, owner, off", base: rOwner, owner: true, allow: true, reason: "ok", settingOff: true},
		{name: "owner without the atom, off", base: rOwner, owner: true, noGrant: true, gate: ovrGate, settingOff: true, reason: "no_grant", audited: true},
		{name: "owner without the atom, on", base: rOwner, owner: true, noGrant: true, gate: ovrGate, reason: "no_grant", audited: true},
		{name: "suspended owner, off", base: rOwner, owner: true, suspended: true, gate: ovrGate, settingOff: true, reason: "user_suspended", audited: true},
		{name: "customer flagged owner, off", base: rCust, mt: "customer", owner: true, gate: ovrGate, settingOff: true, reason: "member_type_ceiling", audited: true},
	}
}

func (c gateCase) world() (*world, reqctx.Actor) {
	mt := c.mt
	if mt == "" {
		mt = "internal"
	}
	w, act := devWorld()
	snap := actorSnap(user, c.base, mt)
	snap.IsOwner = c.owner
	if c.suspended {
		snap.Status = "suspended"
	}
	if !c.noGrant {
		for i := range w.ws.Roles {
			if w.ws.Roles[i].ID == rOwner || w.ws.Roles[i].ID == rAdmin {
				w.ws.Roles[i].Cells = append(w.ws.Roles[i].Cells, allow(ovr)...)
			}
		}
	}
	w.actors[user] = snap
	w.settingOff = c.settingOff
	act.MemberType = reqctx.MemberType(mt)
	return w, act
}

func TestConditionalGateTable(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			w, act := c.world()
			au := &fakeAudit{}
			reg := ovrRegistry(c.gate)
			e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Registry = reg; d.Auditor = au })
			d, err := e.Can(txCtx(user, epA), act, ovr, authz.Scope{})
			if err != nil {
				t.Fatal(err)
			}
			if d.Allow != c.allow || d.Reason != c.reason || d.OwnerException != c.exception {
				t.Fatalf("got allow=%v %q exception=%v, want %+v", d.Allow, d.Reason, d.OwnerException, c)
			}
			if c.reason == "setting_disabled" && d.Setting != ovrGate.Setting {
				t.Fatalf("Setting %q", d.Setting)
			}
			if (len(au.rows) == 1) != c.audited || len(au.rows) > 1 {
				t.Fatalf("audit rows %d, want audited=%v", len(au.rows), c.audited)
			}
		})
	}
}
