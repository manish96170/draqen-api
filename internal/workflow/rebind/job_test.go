package rebind_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

func newJob(t *testing.T, w *world) *rebind.Job {
	t.Helper()
	f := fakeStatuses{byWF: map[uuid.UUID][]*engine.Status{newWF: {st(newA, "unstarted", "a", true), st(newB, "started", "b", false)}}}
	j, err := rebind.NewJob(rebind.Job{DB: &testkit.DB{}, Mover: w, Store: w, Statuses: f, Emit: w, Bump: w})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func run(t *testing.T, j *rebind.Job, p rebind.Payload) error {
	t.Helper()
	raw, _ := json.Marshal(p)
	return j.Run(context.Background(), jobs.Run{Kind: rebind.Kind, Workspace: ws, Payload: raw})
}

func payload(m ...rebind.Pair) rebind.Payload {
	return rebind.Payload{TeamID: team, IssueTypeID: typ, FromWorkflowID: oldWF, ToWorkflowID: newWF, Mapping: m}
}

func TestJobMovesEveryIssueAndSwitchesWithTheLastBatch(t *testing.T) {
	w := newWorld(rebind.BatchSize+37, oldA)
	for i := range 5 {
		w.issues[id("b"+string(rune(i+2000)))] = oldB
	}
	err := run(t, newJob(t, w), payload(rebind.Pair{From: oldA, To: newA}, rebind.Pair{From: oldB, To: newB}))
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range w.issues {
		if s != newA && s != newB {
			t.Fatalf("issue %s left in %s", i, s)
		}
	}
	if w.bound != newWF || w.version != 2 || w.moves != rebind.BatchSize+42 {
		t.Fatalf("bound %s version %d moves %d", w.bound, w.version, w.moves)
	}
	if len(w.emitted) != 1 || w.emitted[0].Type != "issue_type.team_updated" || w.bumps != 1 {
		t.Fatalf("emitted %d, bumps %d", len(w.emitted), w.bumps)
	}
}

func TestJobSwitchesNothingWhileIssuesRemain(t *testing.T) {
	w := newWorld(3, oldA)
	w.failMove = errors.New("db down")
	if err := run(t, newJob(t, w), payload(rebind.Pair{From: oldA, To: newA})); err == nil {
		t.Fatal("a failed move must fail the job")
	}
	if w.bound != oldWF || len(w.emitted) != 0 || w.bumps != 0 {
		t.Fatalf("binding switched or announced with issues left: bound %s, emitted %d", w.bound, len(w.emitted))
	}
}

func TestJobStopsOnAnUnmappedStatusAndOnAForeignTarget(t *testing.T) {
	for name, m := range map[string][]rebind.Pair{"unmapped": nil, "foreign target": {{From: oldA, To: id("elsewhere")}}} {
		w := newWorld(2, oldA)
		if err := run(t, newJob(t, w), payload(m...)); !errors.Is(err, rebind.ErrUnmappedStatus) {
			t.Fatalf("%s: %v", name, err)
		}
		if w.bound != oldWF || w.moves != 0 {
			t.Fatalf("%s: moved %d, bound %s", name, w.moves, w.bound)
		}
	}
}

func TestJobRejectsAShortMoveAndABadPayload(t *testing.T) {
	w := newWorld(4, oldA)
	w.short = true
	if err := run(t, newJob(t, w), payload(rebind.Pair{From: oldA, To: newA})); !errors.Is(err, rebind.ErrShortMove) {
		t.Fatalf("short move: %v", err)
	}
	same := payload()
	same.ToWorkflowID = oldWF
	if err := run(t, newJob(t, newWorld(0, oldA)), same); !errors.Is(err, rebind.ErrBadPayload) {
		t.Fatalf("same workflow: %v", err)
	}
	j := newJob(t, newWorld(0, oldA))
	if err := j.Run(context.Background(), jobs.Run{Workspace: ws, Payload: []byte(`{`)}); !errors.Is(err, rebind.ErrBadPayload) {
		t.Fatalf("garbage payload: %v", err)
	}
	raw, _ := json.Marshal(payload())
	if err := j.Run(context.Background(), jobs.Run{Payload: raw}); !errors.Is(err, rebind.ErrBadPayload) {
		t.Fatalf("no workspace: %v", err)
	}
}

// A resumed job (the binding already points at the new workflow, nothing is left) finishes quietly and announces nothing twice.
func TestJobResumeAfterSwitchIsIdempotent(t *testing.T) {
	w := newWorld(2, newA)
	w.bound = newWF
	if err := run(t, newJob(t, w), payload(rebind.Pair{From: oldA, To: newA})); err != nil {
		t.Fatal(err)
	}
	if w.moves != 0 || w.version != 1 {
		t.Fatalf("resume moved %d, version %d", w.moves, w.version)
	}
}

func TestJobStopsWhenTheBindingWasChanged(t *testing.T) {
	w := newWorld(1, oldA)
	w.bound = id("third")
	if err := run(t, newJob(t, w), payload(rebind.Pair{From: oldA, To: newA})); !errors.Is(err, rebind.ErrBindingChanged) {
		t.Fatalf("err = %v", err)
	}
	if len(w.emitted) != 0 {
		t.Fatal("announced a binding the job did not switch")
	}
}

func TestNewJobNeedsEveryPort(t *testing.T) {
	if _, err := rebind.NewJob(rebind.Job{}); !errors.Is(err, rebind.ErrBadDeps) {
		t.Fatal("empty job accepted")
	}
}

func TestJobRegistersItsKind(t *testing.T) {
	reg := jobs.NewRegistry()
	newJob(t, newWorld(0, oldA)).Register(reg)
	if _, ok := reg.Lookup(rebind.Kind); !ok || rebind.Kind != "workflow.rebind_run" {
		t.Fatal("kind not registered")
	}
}
