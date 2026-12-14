package engine_test

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

var (
	ws, team, typ, wf = id("ws"), id("team"), id("type"), id("wf")
	stA, stB, stC     = id("A"), id("B"), id("C")
	roleDev, roleQA   = id("dev"), id("qa")
	grp               = id("grp")
	userDev, userQA   = id("udev"), id("uqa")
)

// fakeQ is a tenant querier stand-in: the engine under test reaches the database only through the fakes below.
type fakeQ struct{ db.Tx }

type fakeRepo struct {
	bind    engine.Binding
	snap    func() *engine.Snapshot
	locked  map[uuid.UUID]uuid.UUID
	hidden  []engine.HiddenRow
	loads   atomic.Int32
	binds   atomic.Int32
	lockSeq []uuid.UUID
	mu      sync.Mutex
}

func (f *fakeRepo) Binding(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (engine.Binding, error) {
	f.binds.Add(1)
	return f.bind, nil
}

func (f *fakeRepo) Load(context.Context, db.Querier, uuid.UUID, uuid.UUID) (*engine.Snapshot, error) {
	f.loads.Add(1)
	return f.snap(), nil
}

func (f *fakeRepo) LockStatus(_ context.Context, _ db.Querier, _ uuid.UUID, s uuid.UUID) (uuid.UUID, bool, error) {
	f.mu.Lock()
	f.lockSeq = append(f.lockSeq, s)
	f.mu.Unlock()
	w, ok := f.locked[s]
	return w, ok, nil
}

func (f *fakeRepo) Visibility(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]engine.HiddenRow, error) {
	return f.hidden, nil
}

type fakeEpochs struct{ n atomic.Int64 }

func (f *fakeEpochs) Workflow(context.Context, db.Querier, uuid.UUID) (int64, error) {
	return f.n.Load(), nil
}

type fakeMode string

func (m fakeMode) TransitionMode(context.Context, db.Querier, uuid.UUID, uuid.UUID) (string, error) {
	return string(m), nil
}

type fakeHold map[uuid.UUID]engine.Holdings

func (h fakeHold) Holdings(_ context.Context, _ db.Querier, _, user, _ uuid.UUID) (engine.Holdings, error) {
	return h[user], nil
}

type fakeGates struct {
	out   *gates.Outcome
	calls int
	last  *gates.Change
}

func (f *fakeGates) Evaluate(_ context.Context, _ db.Tx, ch *gates.Change) (*gates.Outcome, error) {
	f.calls++
	f.last = ch
	if f.out == nil {
		return &gates.Outcome{}, nil
	}
	return f.out, nil
}

func actor(user uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: user, ActorID: user, MemberType: "internal", ActorType: "user"}
}

func holdings() fakeHold {
	return fakeHold{
		userDev: {MemberType: "internal", Roles: map[uuid.UUID]bool{roleDev: true}, Groups: map[uuid.UUID]bool{}},
		userQA:  {MemberType: "internal", Roles: map[uuid.UUID]bool{roleQA: true}, Groups: map[uuid.UUID]bool{grp: true}},
	}
}

func status(s uuid.UUID, name, cat, key string, def bool) *engine.Status {
	return &engine.Status{ID: s, Name: name, Category: cat, SortKey: key, IsDefault: def}
}

func ptr(u uuid.UUID) *uuid.UUID { return &u }
