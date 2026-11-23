package testkit

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/fleet"
)

// Fleet is a scripted fleet.Runner: Plan returns Items, Check returns Report, Run marks the plan done. IDs come from NewID (default uuid.New).
type Fleet struct {
	mu     sync.Mutex
	Items  []fleet.Item
	Report fleet.SkewReport
	NewID  func() uuid.UUID
	runs   map[uuid.UUID]fleet.RunStatus
}

func (f *Fleet) Plan(_ context.Context, in fleet.PlanInput) (fleet.RunPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	if f.NewID != nil {
		id = f.NewID()
	}
	if f.runs == nil {
		f.runs = map[uuid.UUID]fleet.RunStatus{}
	}
	f.runs[id] = fleet.RunStatus{RunID: id, State: "planned", Total: len(f.Items)}
	return fleet.RunPlan{RunID: id, Mode: in.Mode, Items: slices.Clone(f.Items)}, nil
}

func (f *Fleet) Run(_ context.Context, id uuid.UUID, _ fleet.RunOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.runs[id]
	if !ok {
		return errors.New("testkit: unknown run")
	}
	s.State, s.Done = "done", s.Total
	f.runs[id] = s
	return nil
}

func (f *Fleet) Status(_ context.Context, id uuid.UUID) (fleet.RunStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.runs[id]; ok {
		return s, nil
	}
	return fleet.RunStatus{}, errors.New("testkit: unknown run")
}

func (f *Fleet) Check(context.Context, fleet.CodeVersion) (fleet.SkewReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Report, nil
}
