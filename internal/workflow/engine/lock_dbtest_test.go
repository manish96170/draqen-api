//go:build dbtest

package engine_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// DEC-2 / lock-order step 2: CheckChange holds FOR KEY SHARE on the target status until the issue transaction ends, so the final
// status-deletion transaction (FOR UPDATE) waits for it; a soft-deleted status is status_not_in_workflow.
func TestCheckChangeLocksTargetStatus(t *testing.T) {
	r := newDBRig(t)
	ev, _ := gates.NewEvaluator(gates.Launch(gates.Deps{}), gates.PgLoader{}, nopMatcher{}, nopPolicy{})
	svc, _ := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fakeMode("free"), Holdings: engine.PgHoldings{}, Gates: ev})
	release, held := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	var once sync.Once
	rel := func() { once.Do(func() { close(release) }) }
	t.Cleanup(rel)
	go func() {
		err := r.h.WithTx(reqctxFor(r, "user-dev"), db.TxOptions{Workspace: dws}, func(ctx context.Context, tx db.Tx) error {
			d, err := svc.CheckChange(ctx, tx, engine.ChangeInput{TeamID: dteam, IssueTypeID: dTypeID(), IssueID: dIssueID(), FromStatusID: &dS[0], ToStatusID: dS[1], Actor: r.actor("user-dev"), Via: "ui"})
			if err != nil || !d.Allowed {
				return errors.Join(err, errors.New("not allowed"))
			}
			close(held)
			<-release
			return nil
		})
		if err != nil {
			select {
			case <-held:
			default:
				close(held)
			}
		}
		done <- err
	}()
	<-held
	conn := r.tdb.OwnerConn(t)
	if _, err := conn.Exec(context.Background(), `SELECT set_config('app.workspace_id', '`+dws.String()+`', false), set_config('lock_timeout', '300ms', false)`); err != nil {
		t.Fatal(err)
	}
	_, err := conn.Exec(context.Background(), `SELECT 1 FROM statuses WHERE id = $1 FOR UPDATE`, dS[1])
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "55P03" {
		t.Fatalf("FOR UPDATE on the target status should wait for the issue transaction (55P03), got %v", err)
	}
	if _, err = conn.Exec(context.Background(), `SELECT 1 FROM statuses WHERE id = $1 FOR UPDATE`, dS[0]); err != nil {
		t.Fatalf("the source status is not locked: %v", err)
	}
	rel()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(context.Background(), `SELECT 1 FROM statuses WHERE id = $1 FOR UPDATE`, dS[1]); err != nil {
		t.Fatalf("lock released after commit: %v", err)
	}
}

func TestSoftDeletedTargetIsNotInWorkflow(t *testing.T) {
	r := newDBRig(t)
	r.exec(t, `UPDATE statuses SET deleted_at = now() WHERE id = ':S1:'`)
	ev, _ := gates.NewEvaluator(gates.Launch(gates.Deps{}), gates.PgLoader{}, nopMatcher{}, nopPolicy{})
	svc, _ := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fakeMode("free"), Holdings: engine.PgHoldings{}, Gates: ev})
	err := r.h.WithTx(reqctxFor(r, "user-dev"), db.TxOptions{Workspace: dws}, func(ctx context.Context, tx db.Tx) error {
		d, err := svc.CheckChange(ctx, tx, engine.ChangeInput{TeamID: dteam, IssueTypeID: dTypeID(), FromStatusID: &dS[0], ToStatusID: dS[1], Actor: r.actor("user-dev"), Via: "ui"})
		if err != nil || d.DenyReason != engine.DenyStatusNotInWorkflow {
			t.Errorf("%+v %v", d, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
