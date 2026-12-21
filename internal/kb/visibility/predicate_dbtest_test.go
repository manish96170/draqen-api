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
	tdb.OwnerExec(t, seedSQL(ws, id("wsB")))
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

const (
	pubSet  = "pub pubScoped inD3"
	pubCats = "cPub cD1 cD2 cD3"
	// base is what every customer-class viewer without a matching scope sees.
	baseArts = pubSet + " cust inCust"
	baseCats = pubCats + " cCust"
)

func vw(mt string, cust, tier string, internal bool) visibility.Viewer {
	v := visibility.Viewer{MemberType: mt, CanReadInternal: internal}
	if cust != "" {
		v.CustomerID = idp(cust)
	}
	if tier != "" {
		v.TierID = idp(tier)
	}
	return v
}

var zero = uuid.Nil

// RULE-3: "A viewer with no customer_id (stub, guest) sees only unscoped content", so a tier without a customer matches no scope.
var viewers = []struct {
	name     string
	v        visibility.Viewer
	articles string
	cats     string
}{
	{"anonymous", visibility.Anonymous("en"), pubSet, pubCats},
	{"customer C1 tier T1", vw("customer", "C1", "T1", false), baseArts + " custC1 custT1 inScoped inChild inTier", baseCats + " cScoped cTier cChild"},
	{"customer C2 tier T2", vw("customer", "C2", "T2", false), baseArts, baseCats},
	{"customer C1 tier T2 (grandchild scope)", vw("customer", "C1", "T2", false), baseArts + " custC1 inScoped inChild inGrand", baseCats + " cScoped cChild cGrand"},
	{"customer C1 without tier", vw("customer", "C1", "", false), baseArts + " custC1 inScoped inChild", baseCats + " cScoped cChild"},
	{"customer C1 with zero tier", visibility.Viewer{MemberType: "customer", CustomerID: idp("C1"), TierID: &zero}, baseArts + " custC1 inScoped inChild", baseCats + " cScoped cChild"},
	{"mixed scopes: matching customer only", vw("customer", "C3", "T2", false), baseArts + " mix inMixCat", baseCats + " cScopedMix"},
	{"mixed scopes: matching tier only", vw("customer", "C2", "T3", false), baseArts + " mix inMixCat", baseCats + " cScopedMix"},
	{"mixed scopes: customer without tier", vw("customer", "C3", "", false), baseArts + " mix inMixCat", baseCats + " cScopedMix"},
	{"mixed scopes: neither matches", vw("customer", "C2", "T2", false), baseArts, baseCats},
	{"tier without customer (RULE-3)", vw("customer", "", "T1", false), baseArts, baseCats},
	{"zero customer with tier", visibility.Viewer{MemberType: "customer", CustomerID: &zero, TierID: idp("T1")}, baseArts, baseCats},
	{"stub customer (no customer, no tier)", vw("customer", "", "", false), baseArts, baseCats},
	{"guest", vw("guest", "", "", false), baseArts, baseCats},
	{"customer flagged kb.read.internal", vw("customer", "C1", "T1", true), baseArts + " custC1 custT1 inScoped inChild inTier", baseCats + " cScoped cTier cChild"},
	{"internal without kb.read.internal", vw("internal", "", "", false),
		baseArts + " wider custC1 custT1 mix inScoped inChild inGrand inTier inMixCat custUncat inArchCat",
		baseCats + " cScoped cTier cChild cGrand cScopedMix cArch"},
	{"internal with kb.read.internal", vw("internal", "", "", true),
		baseArts + " wider custC1 custT1 mix inScoped inChild inGrand inTier inMixCat custUncat inArchCat int intInPub pubUnderInt intUncat",
		baseCats + " cScoped cTier cChild cGrand cScopedMix cArch cInt cPubUnderInt"},
}

// TestMatrixAgainstRealSchema is the section 6 matrix on the real migrated schema: seeded workspaces A and B, every viewer kind, the
// exact visible set. Never visible: drafts, in-review, archived and deleted articles, deleted categories and their articles, articles
// under an over-depth chain (inD4, cD4) or a cycle (inCycle, cCycA, cCycB), and anything of workspace B.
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
