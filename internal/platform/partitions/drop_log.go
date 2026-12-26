package partitions

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// partition_job_log is the owner-only record of the drop job (no grant to any runtime role): every observed flip of the operator setting, every first notice, pending
// drop, drop and refusal. It is the audit-style record; the same lines are in DropResult for the job's output.
const (
	jobLockSQL  = `SELECT pg_advisory_xact_lock(hashtextextended('partitions:dropjob', 0))`
	logSQL      = `INSERT INTO partition_job_log (at, kind, subject, detail) VALUES ($1, $2, $3, $4::jsonb)`
	lastFlipSQL = `SELECT detail->>'value' FROM partition_job_log WHERE kind = 'toggle' ORDER BY id DESC LIMIT 1`
	nowSQL      = `SELECT transaction_timestamp()`
	firstSQL    = `SELECT max(at) FROM partition_job_log WHERE kind = 'first_notice'`
	refusedSQL  = `SELECT EXISTS (SELECT 1 FROM partition_job_log WHERE kind = 'refused' AND subject = $1)`
)

func writeLog(ctx context.Context, q sender, at time.Time, kind, subject string, detail map[string]any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return exec(ctx, q, logSQL, at, kind, subject, string(b))
}

// lastFlip is the last recorded value of the setting ("" before the first record).
func lastFlip(ctx context.Context, q sender) (string, error) {
	var v *string
	if err := scanRow(ctx, q, lastFlipSQL, nil, &v); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if v == nil {
		return "", nil
	}
	return *v, nil
}

func firstNotice(ctx context.Context, q sender) (*time.Time, error) {
	var at *time.Time
	err := scanRow(ctx, q, firstSQL, nil, &at)
	return at, err
}
