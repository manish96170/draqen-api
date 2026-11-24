//go:build dbtest

package usage_test

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var errBoom = errors.New("boom")

// standIn is the one thing no merged migration provides: app.set_context (U58 owns the real function). Every table comes from the migrations.
const standIn = `CREATE SCHEMA IF NOT EXISTS app;
CREATE OR REPLACE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false)
RETURNS TABLE (roles_epoch bigint, authz_epoch bigint) LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END $f$;
GRANT USAGE ON SCHEMA app TO draqen_app;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app;`

// faultPool wraps the real db.DB: it can fail a transaction before it starts (from the nth on), lose a commit (the database commits, the
// caller sees an error), crash before commit (rollback, error), and runs every transaction in a non-UTC session zone.
type faultPool struct {
	db.DB
	failBegin   bool
	failFrom    int // fail the nth WithTx and later ones (1-based; 0 = never)
	calls       int
	commitLost  bool
	commitCrash bool
	zone        string
}

func (p *faultPool) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	p.calls++
	if p.failBegin || (p.failFrom > 0 && p.calls >= p.failFrom) {
		return errBoom
	}
	err := p.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error {
		if p.zone != "" {
			if _, err := tx.Exec(ctx, `SELECT set_config('TimeZone', $1, true)`, p.zone); err != nil {
				return err
			}
		}
		if err := fn(ctx, tx); err != nil {
			return err
		}
		if p.commitCrash {
			return errBoom
		}
		return nil
	})
	if err == nil && p.commitLost {
		return errBoom
	}
	return err
}

type noLimits struct{}

func (noLimits) Has(context.Context, uuid.UUID, string) bool                       { return false }
func (noLimits) Limit(context.Context, uuid.UUID, string) (int64, bool)            { return 0, false }
func (noLimits) Check(context.Context, uuid.UUID, string) error                    { return nil }
func (noLimits) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error { return nil }
func (noLimits) Enum(context.Context, uuid.UUID, string) (string, bool)            { return "", false }
func (noLimits) Invalidate(uuid.UUID)                                              {}

type noNotify struct{}

func (noNotify) Crossed(context.Context, usage.Crossing) error { return nil }

func newMeter(t *testing.T, s usage.Sink, clk clock.Clock) *usage.Buffered {
	t.Helper()
	m, err := usage.New(usage.Deps{Sink: s, Clock: clk, Limits: noLimits{}, Notify: noNotify{}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}
