package filter

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// Errors of the compiler. They are Go sentinels, not API codes: a finding of the filter itself is the InvalidFilterError of Validate.
var (
	// ErrNoVisibility: Compile was called without a visibility predicate (nil, empty or the literal TRUE). It fails closed: there is no
	// way to compile an unrestricted list (F07 RULE-1).
	ErrNoVisibility = errors.New("filter: compile needs a visibility predicate")
	// ErrNotCompilable: a valid key or operator that has no SQL form in this compiler yet (relation quantifiers and nested filters,
	// custom fields, full text, other entities: F07-U05 and later).
	ErrNotCompilable = errors.New("filter: no SQL form for this filter yet")
)

// Bounds of one compiled statement. A filter inside the Validate limits stays far below both; they only stop a malformed or very wide
// value list from producing a statement the database would refuse.
const (
	MaxCompiledArgs = 1024
	maxSQLBytes     = 64 * 1024
)

// CompileCtx is what the compiler needs from the request. It is pure data plus the Resolver port: the compiler reads no clock and no
// database. Rel pins Now and the workspace time zone, Access is the viewer's field visibility exactly as for Validate, Viewer is what
// `me` and `mine` resolve to. IncludeArchived is a compile flag (never part of the AST).
type CompileCtx struct {
	WorkspaceID     uuid.UUID
	Access          Ctx
	Viewer          Viewer
	Resolver        Resolver
	Rel             RelCtx
	IncludeArchived bool
}

// Compiled is the WHERE text of an issue query over `issues i` and its positional arguments: tenant, deleted and archived, the
// visibility predicate behind the `/*vis*/` marker, then the user filter. Every value is an argument; the text holds registry columns
// and fixed keywords only.
type Compiled struct {
	Where string
	Args  []any
	Plan  PlanInfo
}

// Compile turns a filter into SQL. vis is the composed visibility predicate (platform/visibility Composed.Where); its arguments are
// numbered in the same allocator, so the caller passes Args as they are. A nil or blank vis is ErrNoVisibility. The filter is validated
// again for the viewer, so an unvalidated document can not reach the emitter.
func Compile(ctx context.Context, cc CompileCtx, e Entity, n Normalized, vis sqlb.Fragment) (Compiled, error) {
	if nilFragment(vis) {
		return Compiled{}, ErrNoVisibility
	}
	if e != EntityIssue {
		return Compiled{}, fmt.Errorf("%w: entity %q", ErrNotCompilable, e)
	}
	if cc.WorkspaceID == uuid.Nil {
		return Compiled{}, bad("a workspace is required")
	}
	nv, probs := Validate(cc.Access, e, n.AST)
	if len(probs) > 0 {
		return Compiled{}, &InvalidFilterError{Problems: probs}
	}
	m := newEmitter(ctx, cc)
	head := tenantHead(m)
	v, err := visSQL(m.b, vis)
	if err != nil {
		return Compiled{}, err
	}
	user, err := m.filter(nv.AST)
	if err != nil {
		return Compiled{}, err
	}
	where := head + " AND " + visMarker + " (" + v + ") AND (" + user + ")"
	if args := m.b.Args(); len(where) > maxSQLBytes || len(args) > MaxCompiledArgs {
		return Compiled{}, ErrTooComplex
	}
	return Compiled{Where: where, Args: m.b.Args(), Plan: m.pl.info(m.nExists)}, nil
}
