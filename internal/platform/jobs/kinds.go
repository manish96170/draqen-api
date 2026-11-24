package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	ErrUnknownKind  = errors.New("jobs: kind is not in job_kinds")
	ErrKindDisabled = errors.New("jobs: kind is disabled")
	ErrBadJob       = errors.New("jobs: invalid job")
)

// Kind is a job_kinds row (data-model 06 9.8). Nothing is cached: the enabled flag and the retry limits are read where they are used, so
// a disabled kind stops at the next enqueue or run.
type Kind struct {
	Key         string
	Queue       string
	MaxAttempts int
	Timeout     time.Duration
	Enabled     bool
	EventKind   string // empty = silent maintenance kind, no job.* events
}

const kindSQL = `SELECT key, queue, max_attempts, timeout_s, enabled, coalesce(event_kind, '') FROM job_kinds WHERE key = $1`

// LoadKind reads one kind. A missing row is ErrUnknownKind; any other error is returned as it is (never "unknown", never "enabled").
func LoadKind(ctx context.Context, q db.Querier, key string) (Kind, error) {
	var k Kind
	var timeout int
	err := rowSQL(ctx, q, kindSQL, key).Scan(&k.Key, &k.Queue, &k.MaxAttempts, &timeout, &k.Enabled, &k.EventKind)
	if errors.Is(err, pgx.ErrNoRows) {
		return Kind{}, fmt.Errorf("%w: %s", ErrUnknownKind, key)
	}
	if err != nil {
		return Kind{}, fmt.Errorf("jobs: load kind: %w", err)
	}
	k.Timeout = time.Duration(timeout) * time.Second
	return k, nil
}
