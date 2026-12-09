package visibility

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// TestLevelOverrideOwnerException covers both signs of F00-U90 and U92 through the real engine: the Owner keeps the override with
// security.admins_see_all off, an Admin does not, and a catalogue or loader without the new field leaves the override off.
func TestLevelOverrideOwnerException(t *testing.T) {
	gate := authz.ConditionalGate{Setting: "security.admins_see_all", OwnerAlways: true}
	for name, tc := range map[string]struct {
		set       string
		gate      authz.ConditionalGate
		flag      bool
		wantAdmin bool
		wantOwner bool
	}{
		"gate, setting on":                   {"true", gate, true, true, true},
		"gate, setting off":                  {"false", gate, true, false, true},
		"gate, setting off, flag not loaded": {"false", gate, false, false, false},
		"no gate in catalogue, setting off":  {"false", authz.ConditionalGate{}, true, false, false},
		"no gate in catalogue, setting on":   {"true", authz.ConditionalGate{}, true, true, true},
		"gate, garbage setting":              {"\"yes\"", gate, true, false, true},
	} {
		w := newWorld(archetypes())
		w.ws.Roles[0].Cells = append(w.ws.Roles[0].Cells, allowAtoms("workspace", uuid.Nil, nil, "security.level.override")...)
		reg := catalog()
		info := reg["security.level.override"]
		info.Conditional, info.Audit = tc.gate, "security"
		reg["security.level.override"] = info
		w.actors[usr(1)].IsOwner = tc.flag
		w.actors[usr(2)].IsOwner = false
		eng := authz.New(authz.Deps{Snapshots: w, Entitlements: fakeEnt{}, Settings: fakeSet{val: tc.set}, Clock: clock.Fake(t0), Registry: reg,
			Auditor: failAudit{}})
		q := &fakeQ{}
		for who, want := range map[string]bool{"owner_member_of_all_teams": tc.wantOwner, "admin_private_team_member": tc.wantAdmin} {
			a := arche(who)
			got, err := LevelOverride(txCtx(q, usr(a.n), epA), eng, fakeSet{val: tc.set}, q, a.actor())
			if err != nil || got != want {
				t.Errorf("%s / %s: got %v %v, want %v", name, who, got, err, want)
			}
		}
	}
}

type failAudit struct{}

func (failAudit) AuditDenied(context.Context, reqctx.Actor, events.AuditRow) error { return errBoom }
