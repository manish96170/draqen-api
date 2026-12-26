package filter

import (
	"context"

	"github.com/google/uuid"
)

// Constraint is an equality or IN constraint on a key the ordering indexes start with, found among the top-level AND conjuncts
// (F07 8.2.3 rule 1). IDs are the resolved ids.
type Constraint struct {
	Key string
	IDs []string
}

// PlanInfo is what the planner learned while compiling. PinTeam is the single team a top-level conjunct pins (uuid.Nil when none or
// several): the caller hands it to the visibility composer as Request.PinTeam (S8 note 0a) before it calls Compile.
type PlanInfo struct {
	Constraints []Constraint
	PinTeam     uuid.UUID
	Risky       bool
	ExistsCount int
}

var constraintKeys = map[string]bool{
	"team": true, "project": true, "cycle": true, "milestone": true, "state": true, "assignee": true, "customer": true,
	"creator": true, "reporter": true, "triage_state": true,
}

// planAcc collects the plan during emission. conj is true while the emitter is on the top-level conjunction (not below an or).
type planAcc struct {
	conj  bool
	cons  []Constraint
	risky bool
}

// enterOr marks the children of an or as non-conjunct and returns the restore function. A top-level or of several branches is risky.
func (p *planAcc) enterOr(n int) func() {
	prev := p.conj
	if prev && n > 1 {
		p.risky = true
	}
	p.conj = false
	return func() { p.conj = prev }
}

func (p *planAcc) constrain(key string, ids []string) {
	if p.conj && constraintKeys[key] {
		p.cons = append(p.cons, Constraint{Key: key, IDs: ids})
	}
}

func (p *planAcc) info(exists int) PlanInfo {
	out := PlanInfo{Constraints: p.cons, Risky: p.risky, ExistsCount: exists}
	var teams []Constraint
	for _, c := range p.cons {
		if c.Key == "team" {
			teams = append(teams, c)
		}
	}
	if len(teams) == 1 && len(teams[0].IDs) == 1 {
		if id, err := uuid.Parse(teams[0].IDs[0]); err == nil {
			out.PinTeam = id
		}
	}
	return out
}

// Plan resolves and plans a filter without a visibility predicate, so the caller can compose visibility with the pinned team first.
// It never produces SQL a caller can run.
func Plan(ctx context.Context, cc CompileCtx, e Entity, n Normalized) (PlanInfo, error) {
	if e != EntityIssue {
		return PlanInfo{}, ErrNotCompilable
	}
	m := newEmitter(ctx, cc)
	if _, err := m.filter(n.AST); err != nil {
		return PlanInfo{}, err
	}
	return m.pl.info(m.nExists), nil
}
