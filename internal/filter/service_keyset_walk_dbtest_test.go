//go:build dbtest

package filter_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestEstimateFractionalKeysetWalkOnPG(t *testing.T) {
	var ds semDS
	raw, err := os.ReadFile("testdata/sem-ds-small.json")
	if err != nil || json.Unmarshal(raw, &ds) != nil {
		t.Fatal("dataset", err)
	}
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 2, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	ws := semUID("estimate-walk")
	seedSem(t, tdb, ws, ds)
	tdb.OwnerExec(t, "UPDATE issues SET estimate_points = CASE number WHEN 1 THEN 1.50 WHEN 2 THEN 1.25 WHEN 3 THEN 1.50 ELSE estimate_points END WHERE workspace_id = '"+ws.String()+"'")
	forward := estimateWalk(t, h, ws, filter.Forward)
	backward := estimateWalk(t, h, ws, filter.Backward)
	slices.Reverse(backward)
	if !slices.Equal(forward, backward) || len(forward) != len(ds.Issues) {
		t.Fatalf("forward %v backward %v", forward, backward)
	}
}

func estimateWalk(t *testing.T, h db.DB, ws uuid.UUID, dir filter.Direction) []string {
	t.Helper()
	o, _ := filter.CompileOrder(filter.EntityIssue, filter.Ordering{ID: "estimate"})
	b := filter.CursorBinding{Workspace: ws, Entity: filter.EntityIssue, Order: o, Direction: dir, ViewerID: uuid.New(), FilterHash: "estimate"}
	now, ring := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), mustRing(t)
	order, _ := o.SQL(dir)
	var out []string
	var cursor *filter.Cursor
	for {
		page := estimatePage(t, h, ws, o, order, dir, cursor)
		if len(page.ids) == 0 {
			return out
		}
		out = append(out, page.ids...)
		id, _ := uuid.Parse(page.lastID)
		token, err := filter.SealCursorAt(ring, b, filter.Cursor{Data: []any{page.lastEstimate}, Now: now, ID: id}, now)
		if err != nil {
			t.Fatal(err)
		}
		opened, err := filter.OpenCursorAt(ring, b, token, now)
		if err != nil {
			t.Fatal(err)
		}
		cursor = &opened
	}
}

type estimatePageResult struct {
	ids          []string
	lastID       string
	lastEstimate any
}

func estimatePage(t *testing.T, h db.DB, ws uuid.UUID, o filter.OrderSQL, order string, dir filter.Direction, cursor *filter.Cursor) estimatePageResult {
	t.Helper()
	where, args, err := filter.KeysetAt(o, cursor, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	args = append([]any{ws}, args...)
	q := "SELECT i.id::text, i.estimate_points::text FROM issues i WHERE i.workspace_id = $1"
	if where != "" {
		q += " AND " + where
	}
	q += " ORDER BY " + order + " LIMIT 2"
	var out estimatePageResult
	err = h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var estimate *string
			if err := rows.Scan(&id, &estimate); err != nil {
				return err
			}
			out.ids = append(out.ids, id)
			out.lastID = id
			if estimate == nil {
				out.lastEstimate = nil
			} else {
				out.lastEstimate = *estimate
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func mustRing(t *testing.T) *cursorkey.Ring {
	t.Helper()
	r, err := cursorkey.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return r
}
