package filter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/text/cases"
)

// Errors of the evaluator. Findings of the filter itself are the codes of errors.go reported through InvalidFilterError.
var (
	ErrIndeterminate = errors.New("filter: result is unknown for this snapshot")
	ErrBadSnapshot   = errors.New("filter: snapshot value has the wrong type")
	ErrTooComplex    = errors.New("filter: evaluation exceeds its step budget")
	ErrBadFilter     = errors.New("filter: malformed filter")
)

// maxSteps bounds the work of one evaluation: one step per comparator, per related row and per element of a set. Nested quantifiers
// multiply row counts, so the budget (not the depth limit alone) is what keeps an evaluation from being a denial of service.
const maxSteps = 1 << 20

// Snapshot is the record view an evaluation reads: registry key -> value. An absent key is unknown to the caller (the result is
// Unknown); a present nil is SQL NULL. Scalars are string, bool, numbers or time.Time (date columns also take `YYYY-MM-DD`). A to-one
// relation is nil, an id string or a Snapshot of the related row (its id under "id"); a to-many relation is a []any of those (nil or
// empty is the empty set). Custom fields use the key `custom_fields.<key>`.
type Snapshot = map[string]any

// EvalCtx is what an evaluation needs from the request. Access carries the viewer's visibility (member type, atoms, custom field
// definitions) exactly as for Validate, so a field the viewer cannot see is refused, never read. Rel pins Now and TZ, Viewer is what
// `me` and `mine` resolve to, and Resolver answers identifiers and keys (nil: only UUIDs, `me` and `mine` resolve).
type EvalCtx struct {
	Access   Ctx
	Viewer   Viewer
	Resolver Resolver
	Rel      RelCtx
}

// InvalidFilterError is returned when the filter does not validate for the viewer (unknown or forbidden field, bad value, limits).
type InvalidFilterError struct{ Problems []Problem }

func (e *InvalidFilterError) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.Path + ": " + p.Code
	}
	return "filter: invalid: " + strings.Join(parts, "; ")
}

// Evaluator is a filter validated once for a viewer, evaluated against many snapshots. It holds no per-snapshot state.
type Evaluator struct {
	ec  EvalCtx
	e   Entity
	ast AST
}

// NewEvaluator validates n for the viewer (the same visibility and limit rules as Validate) and returns an Evaluator.
func NewEvaluator(ec EvalCtx, e Entity, n Normalized) (*Evaluator, error) {
	if _, probs := Validate(ec.Access, e, n.AST); len(probs) > 0 {
		return nil, &InvalidFilterError{Problems: probs}
	}
	return &Evaluator{ec: ec, e: e, ast: n.AST}, nil
}

// Eval evaluates the filter on row. It honours cancellation of ctx, never panics on a malformed snapshot and is deterministic.
func (v *Evaluator) Eval(ctx context.Context, row Snapshot) (Tri, error) {
	return newRun(ctx, v.ec).root(v.e, v.ast, row)
}

// EvaluateTri is NewEvaluator followed by one Eval.
func EvaluateTri(ctx context.Context, ec EvalCtx, e Entity, n Normalized, row Snapshot) (Tri, error) {
	v, err := NewEvaluator(ec, e, n)
	if err != nil {
		return TriUnknown, err
	}
	return v.Eval(ctx, row)
}

// Evaluate reports whether row matches. A result that the snapshot cannot decide is ErrIndeterminate (the matcher runs SQL instead).
func Evaluate(ctx context.Context, ec EvalCtx, e Entity, n Normalized, row Snapshot) (bool, error) {
	t, err := EvaluateTri(ctx, ec, e, n, row)
	if err != nil {
		return false, err
	}
	if t == TriUnknown {
		return false, ErrIndeterminate
	}
	return t == TriTrue, nil
}

type run struct {
	ctx   context.Context
	ec    EvalCtx
	steps int
	refs  map[string]refAnswer
	dates map[string]DateValue
	fold  cases.Caser
}

func newRun(ctx context.Context, ec EvalCtx) *run {
	return &run{ctx: ctx, ec: ec, refs: map[string]refAnswer{}, dates: map[string]DateValue{}, fold: cases.Fold()}
}

func (r *run) charge(n int) error {
	r.steps += n
	if r.steps > maxSteps {
		return ErrTooComplex
	}
	return r.ctx.Err()
}

func bad(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadFilter, fmt.Sprintf(format, args...))
}

func badSnap(key string) error { return fmt.Errorf("%w: %s", ErrBadSnapshot, key) }
