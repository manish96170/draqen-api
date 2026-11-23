package authz_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Columns of every persona row: the atoms below, in this order.
var columns = []string{"issue.read", "issue.update", "issue.delete", "comment.create.external", "comment.read.internal", "role.manage",
	"rule.manage.team", "me.drafts.manage", "instance.audit.read", "field.severity.view", "field.severity.edit",
	"workflow.transition." + st1.String() + "." + st2.String()}

var reasonOf = map[string]string{"ok": "ok", "sus": "user_suspended", "wsi": "workspace_inactive", "ent": "entitlement_required",
	"ceil": "member_type_ceiling", "cred": "credential_scope", "deny": "explicit_deny", "nog": "no_grant", "set": "setting_disabled",
	"vaw": "view_as_write_blocked"}

var user = id(800)

func buildCase(p persona) (*world, reqctx.Actor, authz.Scope, env) {
	e := env{team: tm1}
	snap := actorSnap(user, p.base, p.mt)
	act := reqctx.Actor{WorkspaceID: wsID, UserID: user, MemberType: reqctx.MemberType(p.mt), ActorType: "user", ActorID: user,
		Credential: reqctx.Credential{Kind: "session"}}
	if p.mod != nil {
		p.mod(snap, &act, &e)
	}
	w := &world{ws: baseWorkspace(), entOff: map[string]bool{}, epochs: map[uuid.UUID]reqctx.Epochs{id(801): epA},
		actors: map[uuid.UUID]*authz.ActorSnapshot{user: snap, id(801): actorSnap(id(801), rView2, "internal")}}
	if e.wsOff {
		w.ws.Status = "suspended"
	}
	w.settingOff = e.setOff
	for _, k := range e.entOff {
		w.entOff[k] = true
	}
	res := authz.Scope{TeamID: e.team, ProjectID: prj1, CustomerID: cus1, LabelIDs: []uuid.UUID{lbl1},
		Attrs: authz.Attrs{CreatorID: id(900), AssigneeIDs: []uuid.UUID{id(901)}, StatusCategory: "started"}}
	return w, act, res, e
}

func TestDecisionTable(t *testing.T) {
	cases := 0
	for _, p := range append(personas(), personas2()...) {
		w, act, res, _ := buildCase(p)
		eng := newEngine(t, w, clock.Fake(t0), nil)
		want := strings.Fields(p.want)
		if len(want) != len(columns) {
			t.Fatalf("%s: %d expectations, want %d", p.name, len(want), len(columns))
		}
		for i, atom := range columns {
			cases++
			who := act
			if atom == "instance.audit.read" {
				who.WorkspaceID = uuid.Nil // an instance principal has no workspace (F00:98)
			}
			d, err := eng.Can(txCtx(act.UserID, epA), who, atom, res)
			if err != nil {
				t.Fatalf("%s %s: %v", p.name, atom, err)
			}
			if d.Reason != reasonOf[want[i]] || d.Allow != (want[i] == "ok") {
				t.Errorf("%s / %s: got allow=%v %q, want %s", p.name, atom, d.Allow, d.Reason, want[i])
			}
		}
	}
	if cases < 300 {
		t.Fatalf("decision table has %d cases, RULE-5 needs at least 300", cases)
	}
	t.Logf("decision table: %d cases", cases)
}
