//go:build dbtest

package visibility_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type world struct {
	h  db.DB
	ws uuid.UUID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	ws := id("ws")
	tdb.OwnerExec(t, seedSQL(ws))
	return &world{h: h, ws: ws}
}

func (w *world) names(t *testing.T, table string, v visibility.Viewer) string {
	t.Helper()
	b := &sqlb.Builder{}
	var where string
	if table == "kb_categories" {
		where = visibility.ApplyCategory(b, v, "a")
	} else {
		where = visibility.Apply(b, v, "a")
	}
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: w.ws, UserID: id("u"), ActorID: id("u"), MemberType: "internal", ActorType: "user"})
	var got []string
	err := w.h.WithTx(ctx, db.TxOptions{ReadOnly: true, Workspace: w.ws}, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, "SELECT a.slug FROM "+table+" a WHERE "+where+" ORDER BY a.slug", b.Args()...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			got = append(got, s)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(got, " ")
}

func set(s string) string { f := strings.Fields(s); sort.Strings(f); return strings.Join(f, " ") }

func idp(n string) *uuid.UUID { u := id(n); return &u }

var viewers = []struct {
	name     string
	v        visibility.Viewer
	articles string
	cats     string
}{
	{"anonymous", visibility.Anonymous("en"), "pub pubScoped", "cPub"},
	{"customer C1 tier T1", visibility.Viewer{MemberType: "customer", CustomerID: idp("C1"), TierID: idp("T1")},
		"pub pubScoped cust custC1 custT1 inCust inScoped inChild inTier", "cPub cCust cScoped cTier cChild"},
	{"customer C2 tier T2", visibility.Viewer{MemberType: "customer", CustomerID: idp("C2"), TierID: idp("T2")},
		"pub pubScoped cust inCust", "cPub cCust"},
	{"customer C1 tier T2 (grandchild scope)", visibility.Viewer{MemberType: "customer", CustomerID: idp("C1"), TierID: idp("T2")},
		"pub pubScoped cust custC1 inCust inScoped inChild inGrand", "cPub cCust cScoped cChild cGrand"},
	{"customer C1 without tier", visibility.Viewer{MemberType: "customer", CustomerID: idp("C1")},
		"pub pubScoped cust custC1 inCust inScoped inChild", "cPub cCust cScoped cChild"},
	{"customer without customer, tier T1", visibility.Viewer{MemberType: "customer", TierID: idp("T1")},
		"pub pubScoped cust custT1 inCust inTier", "cPub cCust cTier"},
	{"stub customer (no customer, no tier)", visibility.Viewer{MemberType: "customer"}, "pub pubScoped cust inCust", "cPub cCust"},
	{"guest", visibility.Viewer{MemberType: "guest"}, "pub pubScoped cust inCust", "cPub cCust"},
	{"customer flagged kb.read.internal", visibility.Viewer{MemberType: "customer", CustomerID: idp("C1"), TierID: idp("T1"), CanReadInternal: true},
		"pub pubScoped cust custC1 custT1 inCust inScoped inChild inTier", "cPub cCust cScoped cTier cChild"},
	{"internal without kb.read.internal", visibility.Viewer{MemberType: "internal"},
		"pub pubScoped cust custC1 custT1 inCust inScoped inChild inGrand inTier custUncat inArchCat", "cPub cCust cScoped cTier cChild cGrand cArch"},
	{"internal with kb.read.internal", visibility.Viewer{MemberType: "internal", CanReadInternal: true},
		"pub pubScoped cust custC1 custT1 inCust inScoped inChild inGrand inTier custUncat inArchCat int intInPub pubUnderInt intUncat",
		"cPub cCust cScoped cTier cInt cChild cPubUnderInt cGrand cArch"},
}

// TestMatrixAgainstRealSchema is the section 6 matrix on the real migrated schema: one seeded workspace, every viewer kind, the exact
// visible set. Drafts, in-review, archived and deleted articles, deleted categories and articles under a deleted category never appear.
func TestMatrixAgainstRealSchema(t *testing.T) {
	w := newWorld(t)
	for _, tc := range viewers {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := w.names(t, "kb_articles", tc.v), set(tc.articles); got != want {
				t.Errorf("articles\n got  %s\n want %s", got, want)
			}
			if got, want := w.names(t, "kb_categories", tc.v), set(tc.cats); got != want {
				t.Errorf("categories\n got  %s\n want %s", got, want)
			}
		})
	}
}
