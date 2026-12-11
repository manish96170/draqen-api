//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

var u112Tables = []string{"glossaries", "glossary_entries", "translation_providers", "translation_settings", "translation_cache", "translation_usage",
	"voucher_redemptions", "workspace_discounts", "seat_snapshots", "billing_events", "subscriptions", "invoices",
	"managed_secrets", "managed_secret_versions", "audit_sinks", "audit_verifications"}

const (
	insGlossary = `INSERT INTO glossaries (id, workspace_id, name, scope, team_id, customer_id) VALUES (` + idExpr + `, $1, $2, $3, $4, $5)`
	insEntry    = `INSERT INTO glossary_entries (id, workspace_id, glossary_id, source_lang, term, term_normalized, match_mode, action, replacements) VALUES (` + idExpr + `, $1, $2, 'en', $3, $4, $5, $6, $7::jsonb)`
	insSink     = `INSERT INTO audit_sinks (id, workspace_id, kind, name, config, min_level, filter_restricted) VALUES (` + idExpr + `, $1, $2, 'n', '{}', $3, $4)`
	insVerify   = `INSERT INTO audit_verifications (id, workspace_id, requested_by_id, seq_from, seq_to, status) VALUES (` + idExpr + `, $1, '` + seedUser + `', $2, $3, $4)`
	insVoucher  = `INSERT INTO vouchers (id, code, kind, value, currency, scope, valid_from, valid_to, max_redemptions, redeemed_count, created_by_id) VALUES (` + idExpr + `, $1, $2, $3, $4, 'plan', now(), $5, $6, $7, '` + seedUser + `')`
)

// runSeq is runTries in one transaction where a statement that succeeded stays (a later try may collide with it); a failed one is rolled back.
func runSeq(t *testing.T, e *env, ws uuid.UUID, tries []cfgTry) {
	t.Helper()
	tx, done := inRole(e, t, "draqen_app", ws.String())
	defer done()
	ctx := context.Background()
	for _, c := range tries {
		_, _ = tx.Exec(ctx, `SAVEPOINT u112`)
		tag, err := tx.Exec(ctx, c.sql, c.args...)
		if err != nil {
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT u112`)
		}
		if st := sqlState(err); st != c.state || (err == nil && tag.RowsAffected() != c.rows) {
			t.Errorf("%s: rows %d state %q (%v), want %d %q", c.name, tag.RowsAffected(), st, err, c.rows, c.state)
		}
	}
}

// F00-U112: checks, unique indexes and composite foreign keys of the translation, audit and secret tables, as the app role writes them.
func TestBaseTablesAppConstraints(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	var gB uuid.UUID
	if err := su.QueryRow(ctx, `INSERT INTO glossaries (id, workspace_id, name) VALUES (`+idExpr+`, $1, 'b') RETURNING id`, wsB).Scan(&gB); err != nil {
		t.Fatal(err)
	}
	var gA uuid.UUID
	if err := su.QueryRow(ctx, `INSERT INTO glossaries (id, workspace_id, name) VALUES (`+idExpr+`, $1, 'a') RETURNING id`, wsA).Scan(&gA); err != nil {
		t.Fatal(err)
	}
	tm, cu := uuid.New(), uuid.New()
	e.seedTeam(t, wsA, tm)
	if _, err := su.Exec(ctx, `INSERT INTO customers (id, workspace_id, name, slug) VALUES ($1, $2, 'c', 'c-gloss')`, cu, wsA); err != nil {
		t.Fatal(err)
	}
	runSeq(t, e, wsA, []cfgTry{
		{"second workspace glossary", insGlossary, []any{wsA, "x", "workspace", nil, nil}, 0, "23505"},
		{"unknown glossary scope", insGlossary, []any{wsA, "x", "bogus", nil, nil}, 0, "23514"},
		{"team scope without team", insGlossary, []any{wsA, "x", "team", nil, nil}, 0, "23514"},
		{"workspace scope with team", insGlossary, []any{wsA, "x", "workspace", tm, nil}, 0, "23514"},
		{"team glossary", insGlossary, []any{wsA, "x", "team", tm, nil}, 1, ""},
		{"second glossary of the team", insGlossary, []any{wsA, "x", "team", tm, nil}, 0, "23505"},
		{"customer glossary", insGlossary, []any{wsA, "x", "customer", nil, cu}, 1, ""},
		{"glossary of another workspace", insGlossary, []any{wsB, "x", "team", tm, nil}, 0, "42501"},
		{"entry", insEntry, []any{wsA, gA, "term", "term", "word", "keep", "{}"}, 1, ""},
		{"repeated entry", insEntry, []any{wsA, gA, "term", "term", "word", "keep", "{}"}, 0, "23505"},
		{"same term, other match mode", insEntry, []any{wsA, gA, "term", "term", "exact", "keep", "{}"}, 1, ""},
		{"replace without replacements", insEntry, []any{wsA, gA, "t2", "t2", "word", "replace", "{}"}, 0, "23514"},
		{"replace with replacements", insEntry, []any{wsA, gA, "t2", "t2", "word", "replace", `{"es":"x"}`}, 1, ""},
		{"unknown match mode", insEntry, []any{wsA, gA, "t3", "t3", "bogus", "keep", "{}"}, 0, "23514"},
		{"unknown action", insEntry, []any{wsA, gA, "t3", "t3", "word", "bogus", "{}"}, 0, "23514"},
		{"empty term", insEntry, []any{wsA, gA, "", "", "word", "keep", "{}"}, 0, "23514"},
		{"entry of a glossary of another workspace", insEntry, []any{wsA, gB, "t4", "t4", "word", "keep", "{}"}, 0, "23503"},
		{"entry of another workspace", insEntry, []any{wsB, gB, "t4", "t4", "word", "keep", "{}"}, 0, "42501"},
		{"phrase flag is generated", `INSERT INTO glossary_entries (id, workspace_id, glossary_id, source_lang, term, term_normalized, is_phrase) VALUES (` + idExpr + `, $1, $2, 'en', 'a b', 'a b', false)`, []any{wsA, gA}, 0, "428C9"},
		{"glossary delete with entries", `DELETE FROM glossaries WHERE id = $1`, []any{gA}, 0, "23503"},
	})
}
