package events

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// Deps are the collaborators of a Unit (no spec text: Begin takes none, so they come from WithDeps or Configure; unapproved, owner question).
// The zero value refuses every Emit (no catalogue) and every spill (no store).
type Deps struct {
	Catalogue     Catalogue
	Store         objectstore.Store // payload spill, 200 KB (F00 2.2)
	Metrics       obs.Metrics       // SyncAllocMs; nil discards
	IssueSink     IssueSink         // registered by module issues (F00 section 1 table, row 02)
	MaxChainDepth int               // instance cap, 0 = 10 (events.md envelope maximum)
}

// IssueInsert is what the issues module needs to queue its issue_events insert into the Seal batch (unapproved type, owner question).
type IssueInsert struct {
	Workspace, EventID, ChangeGroupID uuid.UUID
	SyncID                            int64
	Seq                               int
	At                                time.Time
	Row                               IssueEventRow
}

// IssueSink queues the issue_events insert; it must only call b.Queue (no I/O: it runs after the sync_id allocation).
type IssueSink func(b *pgx.Batch, in IssueInsert)

var current atomic.Pointer[Deps]

// Configure installs the process-wide Deps (boot). WithDeps overrides it per context (tests, workers).
func Configure(d Deps) { c := d; current.Store(&c) }

type depsKey struct{}

func WithDeps(ctx context.Context, d Deps) context.Context {
	return context.WithValue(ctx, depsKey{}, d)
}

func depsFrom(ctx context.Context) Deps {
	if d, ok := ctx.Value(depsKey{}).(Deps); ok {
		return d
	}
	if p := current.Load(); p != nil {
		return *p
	}
	return Deps{}
}
