//go:build dbtest

package lifecycle_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

func TestBindingsCountTeamRowsAndDefaults(t *testing.T) {
	r := newRig(t)
	want := map[string]int{"free": 0, "bound": 1, "def": 1}
	for k, n := range want {
		var got int
		err := r.tx(t, true, func(ctx context.Context, tx db.Tx) (err error) {
			got, err = lifecycle.PgStore{}.Bindings(ctx, tx, did("ws"), did(k))
			return err
		})
		if err != nil || got != n {
			t.Errorf("%s: bindings %d err %v, want %d (RULE-30)", k, got, err, n)
		}
	}
}

func TestArchiveRestoreRoundTrip(t *testing.T) {
	r := newRig(t)
	st := lifecycle.PgStore{}
	at := time.Now().UTC()
	err := r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		row, ok, err := st.Row(ctx, tx, did("ws"), did("free"), true)
		if err != nil || !ok || row.ArchivedAt != nil {
			t.Fatalf("row %+v %v %v", row, ok, err)
		}
		v, err := st.SetArchived(ctx, tx, did("ws"), did("free"), &at)
		if err != nil || v != row.Version+1 {
			t.Fatalf("archive version %d err %v", v, err)
		}
		if row, _, err = st.Row(ctx, tx, did("ws"), did("free"), false); err != nil || row.ArchivedAt == nil {
			t.Fatalf("not archived: %+v %v", row, err)
		}
		if _, err = st.SetArchived(ctx, tx, did("ws"), did("free"), nil); err != nil {
			t.Fatal(err)
		}
		u, err := st.Usage(ctx, tx, did("ws"), did("bound"))
		if err != nil || u.Teams != 1 || u.IssueTypes != 1 || u.Issues != 0 {
			t.Fatalf("usage %+v %v", u, err)
		}
		if _, ok, _ = st.Row(ctx, tx, did("ws"), did("nope"), false); ok {
			t.Fatal("unknown row found")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGateTypesAreTheSeededRegistry(t *testing.T) {
	r := newRig(t)
	var got []lifecycle.GateType
	err := r.tx(t, true, func(ctx context.Context, tx db.Tx) (err error) {
		got, err = lifecycle.PgStore{}.GateTypes(ctx, tx)
		return err
	})
	keys := map[string]bool{}
	for _, g := range got {
		keys[g.Key] = len(g.ParamsSchema) > 0 && len(g.ApplicableOn) > 0
	}
	if err != nil || !keys["comment_required"] || !keys["pr_merged"] || !keys["required_fields"] {
		t.Fatalf("gate types %v err %v", keys, err)
	}
}
