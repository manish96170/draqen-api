//go:build dbtest

package filter_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestKeysetCodecsAndNullPhasesOnPG(t *testing.T) {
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
	ws := semUID("keyset-codecs")
	seedSem(t, tdb, ws, ds)
	for _, name := range []string{"manual", "priority", "updated_at", "created_at", "due_date", "start_date", "completed_at", "estimate", "demand", "triage"} {
		for _, dir := range []filter.Direction{filter.Forward, filter.Backward} {
			t.Run(name+"-"+string(dir), func(t *testing.T) { runOrderCodec(t, h, ws, name, false, dir) })
		}
	}
	for _, name := range []string{"due_date", "start_date", "completed_at", "estimate"} {
		for _, dir := range []filter.Direction{filter.Forward, filter.Backward} {
			t.Run(name+"-null-"+string(dir), func(t *testing.T) { runOrderCodec(t, h, ws, name, true, dir) })
		}
	}
}

func runOrderCodec(t *testing.T, h db.DB, ws uuid.UUID, name string, null bool, dir filter.Direction) {
	t.Helper()
	o, err := filter.CompileOrder(filter.EntityIssue, filter.Ordering{ID: name})
	if err != nil {
		t.Fatal(err)
	}
	b := filter.CursorBinding{Workspace: ws, Entity: filter.EntityIssue, Order: o, Direction: dir, ViewerID: uuid.New(), FilterHash: "codec"}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	c := filter.Cursor{Data: codecValues(o, null), Now: now, ID: uuid.New()}
	ring, _ := cursorkey.New(make([]byte, 32))
	token, err := filter.SealCursorAt(ring, b, c, now)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := filter.OpenCursorAt(ring, b, token, now)
	if err != nil {
		t.Fatal(err)
	}
	where, args, err := filter.KeysetAt(o, &opened, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	args = append([]any{ws}, args...)
	if err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM issues i WHERE i.workspace_id = $1 AND "+where, args...).Scan(new(int))
	}); err != nil {
		t.Fatal(err)
	}
}

func codecValues(o filter.OrderSQL, null bool) []any {
	data := make([]any, len(o.Cols)-1)
	for i, col := range o.Cols[:len(o.Cols)-1] {
		if null && col.NullsLast {
			continue
		}
		switch col.Codec {
		case filter.CodecText:
			data[i] = "k1"
		case filter.CodecInt8:
			data[i] = 1
		case filter.CodecNumeric:
			data[i] = "1.5"
		case filter.CodecDate:
			data[i] = "2026-12-27"
		case filter.CodecTime:
			data[i] = time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
		}
	}
	return data
}
