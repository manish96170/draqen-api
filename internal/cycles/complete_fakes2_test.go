package cycles_test

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type moveCall struct {
	IDs       []uuid.UUID
	From      uuid.UUID
	To        *uuid.UUID
	Reason    string
	Group     uuid.UUID
	Workspace uuid.UUID
}

type fakeMover struct {
	w     *world
	calls []moveCall
	err   error
	fail  map[uuid.UUID]string
}

func (f *fakeMover) BatchSetCycle(_ context.Context, _ db.Tx, ws uuid.UUID, ids []uuid.UUID, from uuid.UUID, to *uuid.UUID, reason string, group uuid.UUID) (cycles.MoveResult, error) {
	f.calls = append(f.calls, moveCall{IDs: ids, From: from, To: to, Reason: reason, Group: group, Workspace: ws})
	if f.err != nil {
		return cycles.MoveResult{}, f.err
	}
	var res cycles.MoveResult
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	for _, id := range ids {
		i := f.w.issues[id]
		if code, bad := f.fail[id]; bad {
			res.Failed = append(res.Failed, cycles.MoveFailure{IssueID: id, Code: code})
			continue
		}
		if i == nil || i.WS != ws || i.Cycle == nil || *i.Cycle != from {
			res.Failed = append(res.Failed, cycles.MoveFailure{IssueID: id, Code: "not_in_cycle"})
			continue
		}
		i.Cycle = to
		res.Moved++
	}
	return res, nil
}

type fakeEnq struct {
	jobs []cycles.RolloverJob
	err  error
}

func (f *fakeEnq) Enqueue(_ context.Context, _ db.Tx, _ uuid.UUID, p cycles.RolloverJob) (uuid.UUID, error) {
	if f.err != nil {
		return uuid.Nil, f.err
	}
	f.jobs = append(f.jobs, p)
	return uuid.New(), nil
}

var errMover = errors.New("mover down")
