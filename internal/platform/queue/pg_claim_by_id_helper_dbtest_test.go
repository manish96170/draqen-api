//go:build dbtest

package queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ctxBG = context.Background()

// jobSpec is a jobs row inserted by the admin connection; the zero value is a due, queued test.noop job of workspace ws with the payload SECRET.
type jobSpec struct {
	id       uuid.UUID
	state    string
	runAt    time.Time
	attempts int
	max      int
	group    string
	lockedBy string
	until    time.Time
	kind     string
}

func newJob(t *testing.T, admin *pgx.Conn, ws *uuid.UUID, s jobSpec) uuid.UUID {
	t.Helper()
	if s.id == uuid.Nil {
		s.id = uuid.Must(uuid.NewV7())
	}
	if s.state == "" {
		s.state = "queued"
	}
	if s.runAt.IsZero() {
		s.runAt = time.Now().Add(-time.Minute)
	}
	if s.max == 0 {
		s.max = 5
	}
	if s.kind == "" {
		s.kind = "test.noop"
	}
	var group, by *string
	if s.group != "" {
		group = &s.group
	}
	var until *time.Time
	if s.lockedBy != "" {
		by, until = &s.lockedBy, &s.until
	}
	_, err := admin.Exec(context.Background(), `INSERT INTO jobs (id, workspace_id, queue, kind, payload, state, run_at, attempts, max_attempts, group_key, locked_by, locked_until)
	  VALUES ($1, $2, 'jobs-bulk', $3, '{"secret":"SECRET"}', $4, $5, $6, $7, $8, $9, $10)`, s.id, ws, s.kind, s.state, s.runAt, s.attempts, s.max, group, by, until)
	if err != nil {
		t.Fatal(err)
	}
	return s.id
}

type claimRow struct {
	Outcome  string
	Token    *string
	WS       *uuid.UUID
	Attempts *int
	Payload  *string
}

// callClaim runs ops.claim_job_by_id on a connection of the system role with a 5 minute lease from now.
func callClaim(t testing.TB, c *pgx.Conn, id uuid.UUID, now time.Time) claimRow {
	t.Helper()
	var r claimRow
	err := c.QueryRow(context.Background(), `SELECT r_outcome, r_token, r_workspace, r_attempts, r_payload::text FROM ops.claim_job_by_id($1, 'w', $2, $3)`,
		id, now, now.Add(5*time.Minute)).Scan(&r.Outcome, &r.Token, &r.WS, &r.Attempts, &r.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func stateOf(t *testing.T, admin *pgx.Conn, id uuid.UUID) (state string, attempts int) {
	t.Helper()
	if err := admin.QueryRow(context.Background(), `SELECT state, attempts FROM jobs WHERE id = $1`, id).Scan(&state, &attempts); err != nil {
		t.Fatal(err)
	}
	return state, attempts
}
