package engine_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

type rig struct {
	svc    *engine.Service
	repo   *fakeRepo
	epochs *fakeEpochs
	gates  *fakeGates
	q      db.Tx
}

func edge(tag string, from *uuid.UUID, to uuid.UUID, restricted bool, subs ...engine.Subject) *engine.Edge {
	return &engine.Edge{ID: id(tag), From: from, To: to, Restricted: restricted, Subjects: subs}
}

func allow(kind string, u uuid.UUID) engine.Subject {
	return engine.Subject{Kind: kind, ID: u, Effect: "allow"}
}

func deny(kind string, u uuid.UUID) engine.Subject {
	return engine.Subject{Kind: kind, ID: u, Effect: "deny"}
}

func newRig(t *testing.T, mode string, edges ...*engine.Edge) *rig {
	t.Helper()
	sts := func() *engine.Snapshot {
		return engine.NewSnapshot(wf, 0, []*engine.Status{
			status(stA, "Todo", "unstarted", "a", true), status(stB, "Doing", "started", "b", false), status(stC, "Done", "completed", "c", false),
		}, edges)
	}
	repo := &fakeRepo{bind: engine.Binding{WorkflowID: wf, Enabled: true}, snap: sts, locked: map[uuid.UUID]uuid.UUID{stA: wf, stB: wf, stC: wf}}
	r := &rig{repo: repo, epochs: &fakeEpochs{}, gates: &fakeGates{}, q: fakeQ{}}
	svc, err := engine.New(engine.Deps{Repo: repo, Epochs: r.epochs, Mode: fakeMode(mode), Holdings: holdings(), Gates: r.gates})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	return r
}
