//go:build dbtest

package settings_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// A bare draqen_app session (no workspace GUC) sees zero rows of settings and writes none; setting_defs is read-only to it and the system role
// has no grant on either table (data-model 01 4.5).
func TestBareSessionAndGrants(t *testing.T) {
	r := newRig(t, nil)
	if err := r.set(wsA, "comments.allow_threads", `false`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.d.Pool().QueryRow(bg, `SELECT count(*) FROM settings`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("bare session sees %d rows, err %v", n, err)
	}
	_, err := r.d.Pool().Exec(bg, `INSERT INTO settings (workspace_id, scope_type, scope_id, key, value) VALUES ($1, 'workspace', $1, 'comments.allow_threads', 'true')`, wsA)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Fatalf("a bare session must not write: %v", err)
	}
	for _, sql := range []string{`INSERT INTO setting_defs (key, category, value_type, json_schema, default_value, scopes) VALUES ('a.b','c','bool','{}','true','{workspace}')`,
		`UPDATE setting_defs SET lockable = false`, `DELETE FROM setting_defs`} {
		if _, err := r.d.Pool().Exec(bg, sql); !errors.As(err, &pg) || pg.Code != "42501" {
			t.Errorf("tenant role must not write setting_defs (%s): %v", sql[:20], err)
		}
	}
	var sys, sysDefs bool
	if err := r.d.Pool().QueryRow(bg, `SELECT has_table_privilege('draqen_system', 'settings', 'SELECT,INSERT,UPDATE,DELETE'), has_table_privilege('draqen_system', 'setting_defs', 'SELECT,INSERT,UPDATE')`).Scan(&sys, &sysDefs); err != nil || sys || sysDefs {
		t.Fatalf("draqen_system grants (settings %v, setting_defs %v): this PR adds none, err %v", sys, sysDefs, err)
	}
}

// The service refuses to answer for a workspace other than the transaction's (a forged argument would otherwise read defaults silently).
func TestWorkspaceIsolation(t *testing.T) {
	r := newRig(t, nil)
	if err := r.set(wsA, "comments.allow_threads", `false`); err != nil {
		t.Fatal(err)
	}
	if res, err := r.read(wsB, "comments.allow_threads", settings.Context{}); err != nil || res.Source.Scope != "default" || string(res.Value) != "true" {
		t.Fatalf("workspace B must not see the override of A: %+v %v", res, err)
	}
	err := r.dbh.Read(r.ctx(wsB), func(ctx context.Context, q db.Querier) error {
		_, err := r.eng.Resolve(ctx, q, wsA, "comments.allow_threads", settings.Context{})
		return err
	})
	if !errors.Is(err, settings.ErrForeignWorkspace) {
		t.Fatalf("resolving another workspace: %v", err)
	}
	err = r.tx(wsB, func(ctx context.Context, tx db.Tx) error {
		return r.eng.Set(ctx, tx, wsA, "comments.allow_threads", settings.Source{Scope: "workspace", ID: wsA}, []byte(`true`), admin)
	})
	if !errors.Is(err, settings.ErrForeignWorkspace) {
		t.Fatalf("writing another workspace: %v", err)
	}
	var n int
	if err := r.dbh.Read(r.ctx(wsB), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM settings`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("RLS: B sees %d rows of A", n)
	}
}
