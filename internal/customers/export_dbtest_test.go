//go:build dbtest

package customers

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/db"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// BindForTest is the cursor binding of a list as the service computes it (the test decodes the sealed token with it).
func BindForTest(a reqctx.Actor, ws uuid.UUID, q ListQuery, financial bool) []byte {
	s, _ := specOf(q)
	return bindOf(actorKey(a, financial), ws, s.Query)
}

// SetAfterRead installs the seam between the scope read and the lock of an update.
func (s *Service) SetAfterRead(f func()) { s.afterRead = f }

// ActorKeyForTest is the principal part of the cursor binding of a non-financial list.
func ActorKeyForTest(a reqctx.Actor) string { return actorKey(a, false) }

// ExplainSummary runs EXPLAIN ANALYZE of the summary statement as the connection's role and returns the plan text and the server execution time in ms.
func ExplainSummary(t *testing.T, cn db.Querier, ws, customer uuid.UUID) (string, float64) {
	t.Helper()
	rows, err := cn.Query(context.Background(), "EXPLAIN (ANALYZE, COSTS OFF, SETTINGS) "+sqlSummary, ws, customer)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	var ms float64
	for rows.Next() {
		var l string
		if err = rows.Scan(&l); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(l + "\n")
		_, _ = fmt.Sscanf(l, "Execution Time: %f ms", &ms)
	}
	return plan.String(), ms
}

// SetTxRetry sets the retry budget of the writers' transactions (-1: none).
func (s *Service) SetTxRetry(n int) { s.txRetry = n }

// ExplainCounter returns the plan of the counter statement as the app role (row security on). The planner is steered to indexes (enable_seqscan off) because
// the seed is tiny; the statement is the one the refresh runs. The transaction is read-write (EXPLAIN of an UPDATE starts the executor) and rolled back.
func ExplainCounter(t *testing.T, h db.DB, ws, customer uuid.UUID) (plan string) {
	t.Helper()
	errStop := fmt.Errorf("rollback")
	err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, Retry: 0}, func(ctx context.Context, tx db.Tx) error {
		plan = ""
		if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "EXPLAIN "+sqlCounterRefresh, ws, customer)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l string
			if err = rows.Scan(&l); err != nil {
				return err
			}
			plan += l + "\n"
		}
		if err = rows.Err(); err != nil {
			return err
		}
		return errStop
	})
	if err != nil && err != errStop {
		t.Fatal(err)
	}
	return plan
}

// SetScanSeam installs the counter of raw request rows read by a list call.
func (s *Service) SetScanSeam(f func(n int)) { s.scanned = f }

// CanReadRequestForTest is the per-row read decision of the service (in a read transaction), the oracle of the list tests.
func (s *Service) CanReadRequestForTest(ctx context.Context, a reqctx.Actor, customer uuid.UUID) (ok bool) {
	_ = s.db.Read(reqctx.WithActor(ctx, a), func(ctx context.Context, tx db.Querier) (err error) {
		ok, err = s.canReadRequest(ctx, a, customer)
		return err
	})
	return ok
}

func (s *Service) PlanDebug(ctx context.Context, a reqctx.Actor) (out string) {
	_ = s.db.Read(reqctx.WithActor(ctx, a), func(ctx context.Context, tx db.Querier) error {
		p, err := s.authz.Plan(ctx, a, AtomRequestRead)
		all, deny := p.Trivial()
		out = fmt.Sprintf("%v all=%v deny=%v terms=%+v", err, all, deny, p.Terms())
		return nil
	})
	return out
}

// CanFinancialForTest is the per-row financial decision of the service (in a read transaction).
func (s *Service) CanFinancialForTest(ctx context.Context, a reqctx.Actor, customer uuid.UUID) (ok bool) {
	_ = s.db.Read(reqctx.WithActor(ctx, a), func(ctx context.Context, tx db.Querier) (err error) {
		ok, err = s.canFinancialRead(ctx, a, customer)
		return err
	})
	return ok
}
