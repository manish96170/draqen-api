//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// Vouchers, redemptions, discounts and the mirrors, written as the owner (the app role only reads them).
func TestBaseTablesBilling(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	in := func(name, sql string, want string, args ...any) {
		t.Helper()
		if _, err := su.Exec(ctx, sql, args...); sqlState(err) != want {
			t.Errorf("%s: %v, want state %q", name, err, want)
		}
	}
	in("voucher", insVoucher, "", "SPRING-26", "percent", 20, nil, nil, nil, 0)
	in("same code", insVoucher, "23505", "SPRING-26", "percent", 20, nil, nil, nil, 0)
	in("lower case code", insVoucher, "23514", "spring-27", "percent", 20, nil, nil, nil, 0)
	in("short code", insVoucher, "23514", "ABC", "percent", 20, nil, nil, nil, 0)
	in("percent over 100", insVoucher, "23514", "OVER-100", "percent", 101, nil, nil, nil, 0)
	in("amount without currency", insVoucher, "23514", "AMOUNT-1", "amount", 10, nil, nil, nil, 0)
	in("amount with currency", insVoucher, "", "AMOUNT-2", "amount", 10, "EUR", nil, nil, 0)
	in("fractional free months", insVoucher, "23514", "FREE-1", "free_months", 1.5, nil, nil, nil, 0)
	in("window reversed", insVoucher, "23514", "WINDOW-1", "percent", 5, nil, "2000-01-01", nil, 0)
	in("redeemed over the maximum", insVoucher, "23514", "MAX-1", "percent", 5, nil, nil, 1, 2)
	in("unknown kind", insVoucher, "23514", "KIND-1", "bogus", 5, nil, nil, nil, 0)
	var v uuid.UUID
	if err := su.QueryRow(ctx, `SELECT id FROM vouchers WHERE code = 'SPRING-26'`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	red := `INSERT INTO voucher_redemptions (id, workspace_id, voucher_id, redeemed_by_id, status) VALUES (` + idExpr + `, $1, $2, '00000000-0000-0000-0000-0000000000f1'::uuid, $3)`
	in("redemption", red, "", wsA, v, "active")
	in("redemption twice in a workspace", red, "23505", wsA, v, "active")
	in("redemption in another workspace", red, "", wsB, v, "active")
	in("redemption of an unknown voucher", red, "23503", wsA, uuid.New(), "active")
	in("unknown redemption status", red, "23514", wsA, v, "bogus")
	disc := `INSERT INTO workspace_discounts (id, workspace_id, source, voucher_redemption_id, kind, value, scope, starts_at) VALUES (` + idExpr + `, $1, $2, $3, 'percent', 10, 'plan', now())`
	var rA uuid.UUID
	if err := su.QueryRow(ctx, `SELECT id FROM voucher_redemptions WHERE workspace_id = $1`, wsA).Scan(&rA); err != nil {
		t.Fatal(err)
	}
	in("manual discount", disc, "", wsA, "manual", nil)
	in("manual discount naming a redemption", disc, "23514", wsA, "manual", rA)
	in("voucher discount without redemption", disc, "23514", wsA, "voucher", nil)
	in("voucher discount", disc, "", wsA, "voucher", rA)
	in("voucher discount of a redemption of another workspace", disc, "23503", wsB, "voucher", rA)
	in("redemption points at a discount", `UPDATE voucher_redemptions SET discount_id = (SELECT id FROM workspace_discounts WHERE voucher_redemption_id IS NOT NULL) WHERE workspace_id = $1`, "", wsA)
	in("redemption points at a discount of another workspace", `UPDATE voucher_redemptions SET discount_id = (SELECT id FROM workspace_discounts WHERE voucher_redemption_id IS NOT NULL) WHERE workspace_id = $1`, "23503", wsB)
	in("voucher delete with redemptions", `DELETE FROM vouchers WHERE id = $1`, "23503", v)
	in("discount window reversed", `INSERT INTO workspace_discounts (id, workspace_id, source, kind, value, scope, starts_at, ends_at) VALUES (`+idExpr+`, $1, 'manual', 'percent', 10, 'plan', now(), now() - interval '1 day')`, "23514", wsA)
}

// Seat snapshots, billing events, subscriptions and invoices, written as the owner.
func TestBaseTablesMirrors(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	in := func(name, sql string, want string, args ...any) {
		t.Helper()
		if _, err := su.Exec(ctx, sql, args...); sqlState(err) != want {
			t.Errorf("%s: %v, want state %q", name, err, want)
		}
	}
	seat := `INSERT INTO seat_snapshots (workspace_id, day, internal_count, customer_count, guest_count, suspended_count, excluded_count, billable_seats, seat_policy, peak_billable_seats) VALUES ($1, $2, 1, 0, 0, 0, 0, 1, $3, 1)`
	in("seat snapshot", seat, "", wsA, "2026-12-01", "all_active_humans")
	in("seat snapshot twice a day", seat, "23505", wsA, "2026-12-01", "all_active_humans")
	in("unknown seat policy", seat, "23514", wsA, "2026-12-02", "bogus")
	ev := `INSERT INTO billing_events (id, workspace_id, kind, occurred_at, delta_seats, seats_after, plan_key, status, idempotency_key) VALUES (` + idExpr + `, $1, $2, now(), 1, 1, 'free', 'pending', $3)`
	in("billing event", ev, "", wsA, "seat_added", "k1")
	in("billing event with the same key", ev, "23505", wsA, "seat_added", "k1")
	in("same key in another workspace", ev, "", wsB, "seat_added", "k1")
	in("unknown billing event kind", ev, "23514", wsA, "bogus", "k2")
	sub := `INSERT INTO subscriptions (id, workspace_id, billing_provider, external_customer_id, external_subscription_id, status, plan_key, interval, seats, unit_price_cents, currency, period_start, period_end, last_synced_at) VALUES (` + idExpr + `, $1, $2, 'c', $3, $4, $5, 'month', 1, 0, 'USD', now(), now(), now())`
	in("subscription", sub, "", wsA, "stripe", "sub_1", "active", "free")
	in("second live subscription of the workspace", sub, "23505", wsA, "stripe", "sub_2", "trialing", "free")
	in("same provider id", sub, "23505", wsB, "stripe", "sub_1", "active", "free")
	in("canceled subscription of the workspace", sub, "", wsA, "stripe", "sub_3", "canceled", "free")
	in("unknown plan", sub, "23503", wsB, "stripe", "sub_4", "active", "no-such-plan")
	in("unknown provider", sub, "23514", wsB, "bogus", "sub_5", "active", "free")
	inv := `INSERT INTO invoices (id, workspace_id, subscription_id, external_invoice_id, status, currency, subtotal_cents, total_cents) SELECT ` + idExpr + `, $1, id, $2, 'open', 'USD', 0, 0 FROM subscriptions WHERE external_subscription_id = $3`
	in("invoice", inv, "", wsA, "in_1", "sub_1")
	in("invoice twice", inv, "23505", wsA, "in_1", "sub_1")
	in("invoice of a subscription of another workspace", inv, "23503", wsB, "in_2", "sub_1")
}
