//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// F13-KB-01 (R-2): on a database with two live categories of one path the unique index file fails and changes nothing.
func TestF13KB01PathIndexFailsClosedOnDuplicates(t *testing.T) {
	e := setupFS(t, copyWithout(t, "20261214120"))
	su := e.conn(t, "postgres", "draqen")
	w, u := wsA.String(), "md5('"+wsA.String()+"u1')::uuid"
	cat := func(id, slug, del string) string {
		return `INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path, deleted_at) VALUES (` + wq(id) + `, '` + w + `', '` + slug + `', 'en', 'N', 'a', 'billing', ` + del + `)`
	}
	for _, s := range []string{
		`INSERT INTO users (id, kind, email, name, claimed_at) VALUES (` + u + `, 'human', 'owner@example.test', 'Owner', now())`,
		`INSERT INTO workspaces (id, slug, name, mode, security_policy, created_by_id) VALUES ('` + w + `', 'w1', 'W', 'cross_company', '{"v": 1}', ` + u + `)`,
		cat("c1", "billing", "NULL"), cat("c2", "billing-a", "NULL"), cat("c3", "billing-d", "now()"),
	} {
		suExec(t, su, s)
	}
	e.mig = nil
	ctx := context.Background()
	conn, err := migrate.Dial(ctx, e.dsn("draqen_migrate", "draqen"), 2*time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), e.migFS(), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err == nil || !strings.Contains(err.Error(), "23505") {
		t.Errorf("the migration run did not fail closed on duplicate paths: %v", err)
	}
	if got := column(t, e, `SELECT string_agg(path, ',' ORDER BY slug) FROM kb_categories`); got[0] != "billing,billing,billing" {
		t.Errorf("paths changed: %s", got[0])
	}
}
