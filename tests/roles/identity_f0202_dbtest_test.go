//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F02-02 (3.10.1, 3.26.1): invitation_shares and access_review_items. Columns, keys, grants, RLS and the two-workspace isolation come from the generic identity suites,
// which read the testdata tables; this file holds the rules of the two tables.
func TestInvitationShareAndReviewItemRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	ish := func(inv, issue, extra, vals string) string {
		return `INSERT INTO invitation_shares (id, workspace_id, invitation_id, issue_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', ` + inv + `, ` + issue + vals + `)`
	}
	item := func(review, kind, extra, vals string) string {
		return `INSERT INTO access_review_items (id, workspace_id, review_id, kind, detail` + extra + `) VALUES (gen_random_uuid(), '` + w + `', ` + review + `, '` + kind + `', '{"v": 1}'` + vals + `)`
	}
	decided := ", decision, decided_at"
	runIdTries(t, su, []idTry{
		{"share of a guest invitation", ish(q("ginv1"), "gen_random_uuid()", "", ""), ""},
		{"the same issue twice on one invitation", ish(q("ginv1"), q("issue1"), "", ""), "23505"},
		{"share of an internal invitation", ish(q("inv1"), "gen_random_uuid()", "", ""), "23514"},
		{"share of a missing invitation (the trigger answers before the key)", ish("gen_random_uuid()", "gen_random_uuid()", "", ""), "23514"},
		{"unknown level", ish(q("ginv1"), "gen_random_uuid()", ", level", ", 'admin'"), "23514"},
		{"edit level", ish(q("ginv1"), "gen_random_uuid()", ", level", ", 'edit'"), ""},
		{"note of 501 characters", ish(q("ginv1"), "gen_random_uuid()", ", note", ", repeat('n', 501)"), "23514"},
		{"note of 500 characters", ish(q("ginv1"), "gen_random_uuid()", ", note", ", repeat('n', 500)"), ""},
		{"item", item(q("rev1"), "member", "", ""), ""},
		{"unknown kind", item(q("rev1"), "everything", "", ""), "23514"},
		{"item of a missing review", item("gen_random_uuid()", "member", "", ""), "23503"},
		{"item with a missing role", item(q("rev1"), "member", ", role_id", ", gen_random_uuid()"), "23503"},
		{"item with a missing user", item(q("rev1"), "member", ", user_id", ", gen_random_uuid()"), "23503"},
		{"item that names a role and a ref", item(q("rev1"), "elevation_active", ", role_id, ref_id", ", "+q("r_dev")+", gen_random_uuid()"), ""},
		{"detail that is not an object", `INSERT INTO access_review_items (id, workspace_id, review_id, kind, detail) VALUES (gen_random_uuid(), '` + w + `', ` + q("rev1") + `, 'member', '[]')`, "23514"},
		{"decision without a time", item(q("rev1"), "member", ", decision", ", 'keep'"), "23514"},
		{"time without a decision", item(q("rev1"), "member", ", decided_at", ", now()"), "23514"},
		{"unknown decision", item(q("rev1"), "member", decided, ", 'maybe', now()"), "23514"},
		{"decision keep", item(q("rev1"), "member", decided+", decided_by_id", ", 'keep', now(), "+q("u1")), ""},
		{"note of 501 characters on a decision", item(q("rev1"), "member", decided+", decision_note", ", 'flag', now(), repeat('n', 501)"), "23514"},
	})
	tx, done := idTx(e, t, wsA, nil, false, false)
	defer done()
	if rows, st := try(tx, `UPDATE access_review_items SET detail = '{}' WHERE id = `+q("item1")); st != "42501" {
		t.Errorf("draqen_app updated detail: %d rows, state %q, want 42501", rows, st)
	}
	if rows, st := try(tx, `UPDATE access_review_items SET decision = 'revoke', decided_at = now(), decided_by_id = `+q("u1")+` WHERE id = `+q("item1")); rows != 1 {
		t.Errorf("draqen_app could not record a decision: %d rows, state %q", rows, st)
	}
	if rows, st := try(tx, `UPDATE invitation_shares SET invitation_id = `+q("inv1")+` WHERE id = `+q("ishare1")); st != "42501" {
		t.Errorf("draqen_app moved a share to another invitation: %d rows, state %q, want 42501", rows, st)
	}
}

// Cascades: removing an invitation removes its shares, removing a review removes its items; a review or invitation of workspace B cannot be named from A.
func TestInvitationShareAndReviewItemCascadeAndTenantKeys(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	other := wsB.String()
	runIdTries(t, su, []idTry{
		{"share of an invitation of workspace B (trigger and composite key)", `INSERT INTO invitation_shares (id, workspace_id, invitation_id, issue_id) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + idSQL(wsB, "ginv1") + `, gen_random_uuid())`, "23514"},
		{"item of a review of workspace B", `INSERT INTO access_review_items (id, workspace_id, review_id, kind, detail) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + idSQL(wsB, "rev1") + `, 'member', '{}')`, "23503"},
		{"item with a role of workspace B", `INSERT INTO access_review_items (id, workspace_id, review_id, kind, detail, role_id) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + q("rev1") + `, 'member', '{}', ` + idSQL(wsB, "r_dev") + `)`, "23503"},
	})
	for _, c := range []struct{ del, count string }{
		{`DELETE FROM invitations WHERE id = ` + idSQL(wsB, "ginv1"), `SELECT count(*) FROM invitation_shares WHERE workspace_id = '` + other + `'`},
		{`DELETE FROM access_reviews WHERE id = ` + idSQL(wsB, "rev1"), `SELECT count(*) FROM access_review_items WHERE workspace_id = '` + other + `'`},
	} {
		if _, err := su.Exec(ctx, c.del); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := su.QueryRow(ctx, c.count).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows left (%v)", c.del, n, err)
		}
	}
	var n int
	if err := su.QueryRow(ctx, `SELECT count(*) FROM invitation_shares WHERE workspace_id = $1`, wsA).Scan(&n); err != nil || n == 0 {
		t.Errorf("the shares of workspace A went with workspace B: %d (%v)", n, err)
	}
}

func idSQL(ws uuid.UUID, tag string) string { return "md5('" + ws.String() + tag + "')::uuid" }
