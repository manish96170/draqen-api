// Package fleet plans and runs migrations across all placements (F00 section 16.2).
//
// Owner feature: F00. Interfaces frozen by U42; implemented by a later F00 unit. Quotes multi-company-deployment.md section 6.
// A change to a signature needs a PR to the F00 owners.
package fleet

import (
	"context"

	"github.com/google/uuid"
)

// Runner is the per-placement migration fleet runner (multi-company-deployment.md section 6; F00 16.2, frozen by U42).
// Ring order internal, early, standard, late; parallel across databases, serial within one; a failure halts the ring.
type Runner interface {
	// Plan computes the ordered items and per-database streams.
	Plan(ctx context.Context, in PlanInput) (RunPlan, error)
	Run(ctx context.Context, runID uuid.UUID, o RunOptions) error
	Status(ctx context.Context, runID uuid.UUID) (RunStatus, error)
	// Check is the deploy gate (dq deploy check): every placement with status in (active, read_only, moving) must be at or above min_schema
	// (multi-company-deployment.md section 6 rule 6). An unknown or unreadable schema_head counts as lagging (fail closed).
	Check(ctx context.Context, code CodeVersion) (SkewReport, error)
}

type PlanInput struct {
	Mode       string // expand | contract
	TargetHead map[string]string
	MinSchema  map[string]string
	Rings      []string
}

type RunOptions struct {
	Parallel int
	FailFast bool
	Resume   bool
}

// Item is one migration step of one placement.
type Item struct {
	WorkspaceID uuid.UUID
	DatabaseRef string
	Ring        string
	Module      string
	Target      string
}

type RunPlan struct {
	RunID uuid.UUID
	Mode  string
	Items []Item
}

type RunStatus struct {
	RunID  uuid.UUID
	State  string // planned | running | halted | done | failed
	Total  int
	Done   int
	Failed int
}

// CodeVersion declares the oldest schema per module that a code version tolerates (section 6, rule 1).
type CodeVersion struct {
	Version   string
	MinSchema map[string]string
}

type Lagging struct {
	WorkspaceID uuid.UUID
	DatabaseRef string
	Module      string
	Have        string
	Need        string
}

type SkewReport struct {
	OK      bool
	Lagging []Lagging
}
