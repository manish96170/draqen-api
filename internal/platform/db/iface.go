package db

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Mode is "neon" (DEFAULT) | "rds" | "rds-proxy" | "pg" (env DB_MODE; CDK context dbAccess).
type Mode string

// Profile selects the pools Open may build: the api profile has no system pool (role/pool matrix).
type Profile string

const (
	ProfileAPI       Profile = "api"
	ProfileWorker    Profile = "worker"
	ProfileScheduler Profile = "scheduler"
	ProfileMigrate   Profile = "migrate"
	ProfileTest      Profile = "test"
)

type Config struct {
	Mode           Mode
	Profile        Profile // additive to the doc: Open "returns only the pools the runtime profile permits"
	AppDSN         string  // role draqen_app (RLS enforced, NOBYPASSRLS), pooled endpoint for neon/rds-proxy
	SystemDSN      string  // role draqen_system (NOINHERIT, column grants), workers/scheduler only; empty in api
	AuthDSN        string  // role draqen_auth, pre-tenant realm resolution; optional
	MigrateDSN     string  // DIRECT connection, owner role, never pooled/proxied
	PoolMax        int32
	PoolMin        int32 // 0 on Lambda
	ConnMaxLife    time.Duration
	ConnMaxIdle    time.Duration
	StmtTimeout    time.Duration // set via set_config(..., true) per tx on neon, never a startup parameter
	ConnectTimeout time.Duration
	WakeRetries    int // neon: only before the first statement ran
	AcquireTimeout time.Duration
	// Router replaces the single-DSN fields when tenancy.mode = multi_db (F00 16.2); the DSN fields stay for single_db and tests.
	Router Router
}

// Querier is satisfied by pgx.Tx and *pgxpool.Pool; repos accept this, never *Pool.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
	CopyFrom(ctx context.Context, t pgx.Identifier, cols []string, src pgx.CopyFromSource) (int64, error)
}

type TxOptions struct {
	ReadOnly  bool
	Isolation pgx.TxIsoLevel // default ReadCommitted
	Timeout   time.Duration
	System    bool // run on the SystemDSN pool WITHOUT tenant GUCs (relay, queue claim, sweeps)
	Retry     int  // retries on 40001/40P01, default 2 (read-write), 0 for System
	Workspace uuid.UUID
	// Placement is required for System txs outside single_db mode (F00 16.1 rule 5, 16.2); a System tx without it fails there.
	Placement *tenancy.Placement
	// ReadOnlyHint allows a read tx on a read_only placement (F00 16.2).
	ReadOnlyHint bool
}

// DB: WithTx begins, runs SELECT app.set_context from the actor in ctx, runs fn, commits. fn may be re-run on
// serialization/deadlock failures: it must be free of external side effects (use tx.OnCommit hooks). Panics roll back and re-panic.
type DB interface {
	WithTx(ctx context.Context, opts TxOptions, fn func(ctx context.Context, tx Tx) error) error
	// Read is a read-only tx on the app pool with GUCs, for GET handlers (no sync_id, no outbox).
	Read(ctx context.Context, fn func(ctx context.Context, q Querier) error) error
	Prober() Prober
	Close()
}

type Tx interface {
	Querier
	OnCommit(func(ctx context.Context)) // best-effort kicks (relay kick, SQS send); never for correctness
	Raw() pgx.Tx
}

type Prober interface {
	Probe(ctx context.Context) Status
}

type Status struct {
	Mode          Mode
	Reachable     bool
	LatencyMS     int64
	PoolIdle      int32
	PoolInUse     int32
	PoolMax       int32
	ServerVersion string
	MigrationHead map[string]string
	Replica       bool
}
