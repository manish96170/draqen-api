//go:build dbtest

package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestTwoStepClaim(t *testing.T) {
	admin, appDSN, sysDSN := startRoles(t)
	if admin == nil {
		return
	}
	d := openPools(t, appDSN, sysDSN)
	t.Run("system role is bounded", func(t *testing.T) { systemIsBounded(t, sysDSN) })
	t.Run("claim as system, payload as app", func(t *testing.T) { claimThenApp(t, admin, d) })
	t.Run("other workspace sees nothing, claim released", func(t *testing.T) { otherWorkspace(t, admin, d) })
}

func systemIsBounded(t *testing.T, sysDSN string) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, sysDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `SELECT payload FROM jobs`); sqlState(err) != "42501" {
		t.Fatalf("payload read as draqen_system: %v", err)
	}
	if _, err := conn.Exec(ctx, `SET ROLE draqen_app`); sqlState(err) != "42501" {
		t.Fatalf("SET ROLE draqen_app as draqen_system: %v", err)
	}
}

func claimThenApp(t *testing.T, admin *pgx.Conn, d db.DB) {
	ctx := context.Background()
	id := seedJob(t, admin, uuid.New())
	var takeRole, runRole, payload string
	c := db.Claim[claimed]{
		Take:      takeJob(&takeRole, id),
		Workspace: func(c claimed) uuid.UUID { return c.ws },
		Run: func(ctx context.Context, tx db.Tx, c claimed) error {
			if err := tx.QueryRow(ctx, `SELECT current_user::text`).Scan(&runRole); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT payload::text FROM jobs WHERE id = $1`, c.id).Scan(&payload)
		},
	}
	if ran, err := c.Do(ctx, d); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	if takeRole != "draqen_system" || runRole != "draqen_app" || payload != `{"k": "v"}` {
		t.Fatalf("take as %q, run as %q, payload %q", takeRole, runRole, payload)
	}
	if ran, err := c.Do(ctx, d); err == nil || ran {
		t.Fatalf("a second claim of the same row must find nothing: ran=%v err=%v", ran, err)
	}
}

func otherWorkspace(t *testing.T, admin *pgx.Conn, d db.DB) {
	ctx := context.Background()
	id := seedJob(t, admin, uuid.New())
	var role string
	released := false
	c := db.Claim[claimed]{
		Take:      takeJob(&role, id),
		Workspace: func(claimed) uuid.UUID { return uuid.New() },
		Run: func(ctx context.Context, tx db.Tx, c claimed) error {
			return tx.QueryRow(ctx, `SELECT payload::text FROM jobs WHERE id = $1`, c.id).Scan(new(string))
		},
		Release: func(ctx context.Context, c claimed) error {
			released = true
			return d.WithTx(ctx, db.SystemTx(nil), func(ctx context.Context, tx db.Tx) error {
				_, err := tx.Exec(ctx, `UPDATE jobs SET state = 'queued' WHERE id = $1`, c.id)
				return err
			})
		},
	}
	if _, err := c.Do(ctx, d); !errors.Is(err, pgx.ErrNoRows) || !released {
		t.Fatalf("err=%v released=%v", err, released)
	}
	var state string
	if err := admin.QueryRow(ctx, `SELECT state FROM jobs WHERE id = $1`, id).Scan(&state); err != nil || state != "queued" {
		t.Fatalf("state=%q err=%v", state, err)
	}
}
