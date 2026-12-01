//go:build dbtest

package roles

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

const mergeSQL = `SELECT bucket_level, merged_at FROM ops.limiter_merge_bucket($1, $2, $3, $4, $5, $6, $7)`

// D3: draqen_system has no table access to rate_limit_buckets at all; the limiter reaches one bucket at a time through two definer functions.
func TestSystemHasNoDirectBucketAccess(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	for _, q := range []string{`SELECT * FROM rate_limit_buckets`, `SELECT count(*) FROM rate_limit_buckets`, `SELECT level FROM rate_limit_buckets`, `SELECT row_to_json(b) FROM rate_limit_buckets b`,
		`INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, level, capacity, leak_per_s, updated_at) VALUES ('ip', 'x', 'r', 0, 1, 1, now())`,
		`UPDATE rate_limit_buckets SET level = 0`, `DELETE FROM rate_limit_buckets`, `TRUNCATE rate_limit_buckets`} {
		if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("system role ran %q: %v", q, err)
		}
	}
	for _, u := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		c := e.conn(t, u, "draqen")
		if _, err := c.Exec(ctx, mergeSQL, wsA, "user", "u", "r", 1.0, 10.0, 1.0); sqlState(err) != "42501" {
			t.Errorf("%s executes the merge function: %v", u, err)
		}
		if _, err := c.Exec(ctx, `SELECT * FROM ops.limiter_read_bucket($1, 'user', 'u', 'r')`, wsA); sqlState(err) != "42501" {
			t.Errorf("%s executes the read function: %v", u, err)
		}
	}
}

func TestLimiterMergeAddressesOneKey(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys, su := e.conn(t, "draqen_system", "draqen"), e.conn(t, "postgres", "draqen")
	var lvl float64
	var at time.Time
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "u1", "r", 5.0, 10.0, 0.001).Scan(&lvl, &at); err != nil || math.Abs(lvl-5) > 0.01 {
		t.Fatalf("create: %v %v", lvl, err)
	}
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "u1", "r", 3.0, 10.0, 0.001).Scan(&lvl, &at); err != nil || math.Abs(lvl-8) > 0.05 {
		t.Fatalf("merge adds the cost: %v %v", lvl, err)
	}
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "u1", "r", -100.0, 10.0, 0.001).Scan(&lvl, &at); err != nil || lvl != 0 {
		t.Fatalf("a refund floors at zero: %v %v", lvl, err)
	}
	if err := sys.QueryRow(ctx, `SELECT bucket_level FROM ops.limiter_read_bucket($1, 'user', 'u1', 'r')`, wsA).Scan(&lvl); err != nil || lvl != 0 {
		t.Fatalf("read: %v %v", lvl, err)
	}
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM ops.limiter_read_bucket($1, 'user', 'nobody', 'r')`, wsA).Scan(&n); err != nil || n != 0 {
		t.Fatalf("an absent key returns no row: %d %v", n, err)
	}
	// a key owned by workspace B is neither readable nor changeable through workspace A's address: nothing is returned and nothing changes
	var bID string
	if err := su.QueryRow(ctx, `SELECT subject_id FROM rate_limit_buckets WHERE workspace_id = $1`, wsB).Scan(&bID); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM ops.limiter_read_bucket($1, 'user', $2, 'r')`, wsA, bID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("B's bucket read through A's address: %d %v", n, err)
	}
	if _, err := sys.Exec(ctx, mergeSQL, wsA, "user", bID, "r", 7.0, 10.0, 1.0); sqlState(err) != "23505" {
		t.Fatalf("A's merge into B's key must be refused (23505): %v", err)
	}
	var bl float64
	if err := su.QueryRow(ctx, `SELECT level FROM rate_limit_buckets WHERE workspace_id = $1 AND subject_id = $2`, wsB, bID).Scan(&bl); err != nil || bl != 0 {
		t.Fatalf("B's bucket changed: %v %v", bl, err)
	}
	if err := su.QueryRow(ctx, `SELECT count(*) FROM rate_limit_buckets`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("expected 3 buckets, got %d %v", n, err)
	}
	// a bucket without a workspace (an IP) and the nil uuid address the same global key
	if err := sys.QueryRow(ctx, mergeSQL, nil, "ip", "1.2.3.4", "r", 1.0, 5.0, 1.0).Scan(&lvl, &at); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM ops.limiter_read_bucket('00000000-0000-0000-0000-000000000000', 'ip', '1.2.3.4', 'r')`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("nil uuid and NULL are the same global key: %d %v", n, err)
	}
}

// Leak over time: the level the function returns is max(0, level - leak x dt) + cost at the database clock.
func TestLimiterLeaksWithTime(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sys, su := e.conn(t, "draqen_system", "draqen"), e.conn(t, "postgres", "draqen")
	var lvl float64
	var at time.Time
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "leaky", "r", 10.0, 100.0, 2.0).Scan(&lvl, &at); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `UPDATE rate_limit_buckets SET updated_at = updated_at - interval '3 seconds' WHERE subject_id = 'leaky'`); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, `SELECT bucket_level FROM ops.limiter_read_bucket($1, 'user', 'leaky', 'r')`, wsA).Scan(&lvl); err != nil || math.Abs(lvl-4) > 0.2 {
		t.Fatalf("10 - 2 x 3 = 4: %v %v", lvl, err)
	}
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "leaky", "r", 1.0, 100.0, 2.0).Scan(&lvl, &at); err != nil || math.Abs(lvl-5) > 0.2 {
		t.Fatalf("leak then add: %v %v", lvl, err)
	}
}

func TestLimiterArgumentsAreValidated(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	long := strings.Repeat("x", 300)
	for name, a := range map[string][]any{
		"unknown kind": {wsA, "root", "u", "r", 1.0, 10.0, 1.0}, "null kind": {wsA, nil, "u", "r", 1.0, 10.0, 1.0}, "null id": {wsA, "user", nil, "r", 1.0, 10.0, 1.0},
		"empty id": {wsA, "user", "", "r", 1.0, 10.0, 1.0}, "empty dimension": {wsA, "user", "u", "", 1.0, 10.0, 1.0}, "long id": {wsA, "user", long, "r", 1.0, 10.0, 1.0},
		"NaN cost": {wsA, "user", "u", "r", math.NaN(), 10.0, 1.0}, "infinite cost": {wsA, "user", "u", "r", math.Inf(1), 10.0, 1.0}, "huge cost": {wsA, "user", "u", "r", 1e12, 10.0, 1.0},
		"null cost": {wsA, "user", "u", "r", nil, 10.0, 1.0}, "zero capacity": {wsA, "user", "u", "r", 1.0, 0.0, 1.0}, "negative capacity": {wsA, "user", "u", "r", 1.0, -1.0, 1.0},
		"NaN capacity": {wsA, "user", "u", "r", 1.0, math.NaN(), 1.0}, "negative leak": {wsA, "user", "u", "r", 1.0, 10.0, -1.0}, "infinite leak": {wsA, "user", "u", "r", 1.0, 10.0, math.Inf(1)},
		"null leak": {wsA, "user", "u", "r", 1.0, 10.0, nil},
	} {
		if _, err := sys.Exec(ctx, mergeSQL, a...); sqlState(err) != "22023" {
			t.Errorf("%s: want 22023, got %v", name, err)
		}
	}
	for name, a := range map[string][]any{"unknown kind": {wsA, "root", "u", "r"}, "null id": {wsA, "user", nil, "r"}, "empty dimension": {wsA, "user", "u", ""}} {
		if _, err := sys.Exec(ctx, `SELECT * FROM ops.limiter_read_bucket($1, $2, $3, $4)`, a...); sqlState(err) != "22023" {
			t.Errorf("read %s: want 22023, got %v", name, err)
		}
	}
	var n int
	if err := e.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT count(*) FROM rate_limit_buckets`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused call left %d rows: %v", n, err)
	}
}
