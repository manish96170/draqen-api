//go:build dbtest

package scopes_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func uid(s string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb09/"+s)) }

// world is two workspaces, each with a customer, a deleted customer, a tier, an article and a category (ids uid(<ws>/<name>)).
type world struct {
	tdb  *testkit.TestDB
	h    db.DB
	a, b uuid.UUID
}

const seedWS = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO customers (id, workspace_id, name, slug) VALUES (':cust:', ':WS:', 'C', 'c'), (':gone:', ':WS:', 'G', 'g'), (':merged:', ':WS:', 'M', 'm');
UPDATE customers SET deleted_at = now() WHERE id = ':gone:';
UPDATE customers SET merged_into_customer_id = ':cust:' WHERE id = ':merged:';
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key) VALUES (':tier:', ':WS:', 't', 'T', 'a'), (':arch:', ':WS:', 'old', 'Old', 'b');
UPDATE customer_tiers SET archived_at = now() WHERE id = ':arch:';
INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (':grp:', ':WS:', 'en', 'article');
INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag) VALUES (':art:', ':WS:', ':grp:', 'en', 'a', 'e');
INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path) VALUES (':cat:', ':WS:', 'c', 'en', 'C', 'a', 'c');
`

func (w *world) id(ws uuid.UUID, name string) uuid.UUID { return uid(ws.String() + "/" + name) }

func newWorld(t *testing.T, tag string) *world {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	w := &world{tdb: tdb, h: h, a: uid(tag + "/A"), b: uid(tag + "/B")}
	for _, ws := range []uuid.UUID{w.a, w.b} {
		sql := strings.ReplaceAll(seedWS, ":WS:", ws.String())
		for _, n := range []string{"cust", "gone", "merged", "tier", "arch", "grp", "art", "cat"} {
			sql = strings.ReplaceAll(sql, ":"+n+":", w.id(ws, n).String())
		}
		tdb.OwnerExec(t, sql)
	}
	return w
}

// app runs fn in a transaction of the application role (draqen_app) in workspace ws.
func (w *world) app(t *testing.T, ws uuid.UUID, fn func(ctx context.Context, q db.Querier) error) error {
	t.Helper()
	return w.h.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx) })
}

func (w *world) insert(t *testing.T, ws uuid.UUID, tt string, target uuid.UUID, st string, scope uuid.UUID) error {
	t.Helper()
	return w.app(t, ws, func(ctx context.Context, q db.Querier) error {
		_, err := q.Exec(ctx, `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5)`, ws, tt, target, st, scope)
		return err
	})
}

func (w *world) count(t *testing.T, ws uuid.UUID, target uuid.UUID) (n int) {
	t.Helper()
	err := w.app(t, ws, func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1`, target).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// refusedRef fails unless err is the 23514 of ck_kb_audience_scopes_ref with the DETAIL want (target or scope).
func refusedRef(t *testing.T, err error, want string) {
	t.Helper()
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != "ck_kb_audience_scopes_ref" || pg.Detail != want {
		t.Fatalf("want 23514 ck_kb_audience_scopes_ref (%s), got %v", want, err)
	}
}
