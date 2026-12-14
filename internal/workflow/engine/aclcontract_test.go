package engine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

// The in-memory engine passes the same contract the pgx-backed one passes in the dbtest (aclcontract_dbtest_test.go): the fake holdings
// are built from the case, decoys are ignored (they are rows the fake store never holds).
func TestAclReaderContractFake(t *testing.T) {
	acltest.Run(t, func(t *testing.T, c acltest.Case) acltest.Instance {
		return fakeInstance(t, c.User, c.Edges, nil, c.Inherited, c.NoInherit)
	})
}

func TestHiddenContractFake(t *testing.T) {
	acltest.RunHidden(t, func(t *testing.T, c acltest.HiddenCase) acltest.Instance {
		return fakeInstance(t, c.User, nil, c.Rows, c.Inherited, c.NoInherit)
	})
}

func fakeInstance(t *testing.T, user string, cedges []acltest.Edge, rows []acltest.HiddenRow, inherited []string, noInherit bool) acltest.Instance {
	{
		st := [3]uuid.UUID{stA, stB, stC}
		var edges []*engine.Edge
		for i, e := range cedges {
			var from *uuid.UUID
			if e.From >= 0 {
				from = &st[e.From]
			}
			subs := make([]engine.Subject, len(e.Subjects))
			for j, s := range e.Subjects {
				subs[j] = engine.Subject{Kind: s.Kind, Effect: s.Effect}
				if s.Kind == "member_type" {
					subs[j].MemberType = s.Ref
				} else {
					subs[j].ID = acltest.ID(s.Ref)
				}
			}
			edges = append(edges, &engine.Edge{ID: id("e" + string(rune('a'+i))), From: from, To: st[e.To], Restricted: e.Restricted, Subjects: subs})
		}
		r := newRig(t, "free", edges...)
		holds := fakeHold{
			acltest.ID(acltest.UserDev):      {MemberType: "internal", Roles: map[uuid.UUID]bool{acltest.ID(acltest.RoleDev): true}},
			acltest.ID(acltest.UserQA):       {MemberType: "internal", Roles: map[uuid.UUID]bool{acltest.ID(acltest.RoleQA): true}, Groups: map[uuid.UUID]bool{acltest.ID(acltest.GroupOps): true}},
			acltest.ID(acltest.UserNobody):   {MemberType: "internal", Roles: map[uuid.UUID]bool{}},
			acltest.ID(acltest.UserCustomer): {MemberType: "customer", Roles: map[uuid.UUID]bool{}},
		}
		svc, err := engine.New(engine.Deps{Repo: r.repo, Epochs: r.epochs, Mode: fakeMode("free"), Holdings: holds, Gates: &fakeGates{out: &gates.Outcome{}}})
		if err != nil {
			t.Fatal(err)
		}
		u := acltest.ID(user)
		if h, ok := holds[u]; ok && !noInherit {
			for _, role := range inherited {
				h.Roles[acltest.ID(role)] = true
			}
		}
		for _, hr := range rows {
			s := engine.Subject{Kind: hr.Subject.Kind}
			if s.Kind == "member_type" {
				s.MemberType = hr.Subject.Ref
			} else {
				s.ID = acltest.ID(hr.Subject.Ref)
			}
			r.repo.hidden = append(r.repo.hidden, engine.HiddenRow{StatusID: st[hr.Status], Subject: s})
		}
		a := reqctx.Actor{WorkspaceID: ws, UserID: u, ActorID: u, ActorType: "user", MemberType: reqctx.MemberType(holds[u].MemberType)}
		return acltest.Instance{Reader: svc, Q: r.q, Actor: a, Team: team, Workflow: wf, Statuses: st,
			Hidden: func(ctx context.Context, q db.Querier) (map[uuid.UUID]struct{}, error) {
				return svc.HiddenStatusIDs(ctx, q, a, team)
			}}
	}
}
