//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// M06: the nil subject is the workspace row, never a member.
func TestNilSubjectHasNoMemberEpoch(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	bump(t, app, wsA, authzepoch.Change{Roles: true})
	inTx(t, app, wsA, func(ctx context.Context, tx pgx.Tx) {
		got, err := authzepoch.Read(ctx, tx, wsA, uuid.Nil)
		if err != nil || got != (reqctx.Epochs{Roles: 1}) {
			t.Errorf("Read(nil user) = %+v %v, want only the workspace epoch", got, err)
		}
	})
	if got := pair(t, app, wsA, uuid.Nil); got != (reqctx.Epochs{Roles: 1}) {
		t.Errorf("set_context with the nil uuid as user = %+v, want only the workspace epoch", got)
	}
	tx2 := app2(t, e)
	if err := authzepoch.BumpSubjects(txCtxOf(tx2, wsA), tx2, wsA, uuid.Nil); !errors.Is(err, authzepoch.ErrNilID) {
		t.Errorf("bump of the nil subject: %v", err)
	}
}

func app2(t *testing.T, e *env) pgx.Tx {
	a, _ := openPair(t, e)
	return a
}

// M07: a forged context reaches the rows of another workspace (ws_isolation follows the forgeable GUC, as on every tenant table), but only as far as a
// bump: it cannot jump an epoch, push it to the bigint limit, lower it or start a row above 1.
func TestForgedContextCanOnlyBumpByOne(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	bump(t, app, wsB, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	ctx := context.Background()
	if _, err := app.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsB.String()); err != nil {
		t.Fatal(err)
	}
	defer resetGUC(t, app)
	for name, q := range map[string]string{
		"overflow":     `UPDATE authz_epochs SET authz_epoch = 9223372036854775807`,
		"jump":         `UPDATE authz_epochs SET authz_epoch = authz_epoch + 2`,
		"lower":        `UPDATE authz_epochs SET authz_epoch = authz_epoch - 1`,
		"step to max":  `UPDATE authz_epochs SET authz_epoch = authz_epoch + 9223372036854775000`,
		"insert above": `INSERT INTO authz_epochs (workspace_id, subject_id, authz_epoch) VALUES ('` + wsB.String() + `', gen_random_uuid(), 500)`,
	} {
		_, err := app.Exec(ctx, q)
		var pe *pgconn.PgError
		if name == "insert above" {
			var got int64
			if err != nil || app.QueryRow(ctx, `SELECT max(authz_epoch) FROM authz_epochs WHERE authz_epoch >= 500`).Scan(&got) == nil && got != 0 {
				t.Errorf("%s: a new row must start at 1: %v %d", name, err, got)
			}
			continue
		}
		if !errors.As(err, &pe) || pe.Code != "23514" && pe.Code != "22003" {
			t.Errorf("%s: want a refusal, got %v", name, err)
		}
	}
	if tag, err := app.Exec(ctx, `UPDATE authz_epochs SET authz_epoch = authz_epoch + 1`); err != nil || tag.RowsAffected() < 2 {
		t.Errorf("a bump by one must still work: %v", err)
	}
}
