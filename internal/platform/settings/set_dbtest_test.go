//go:build dbtest

package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// outboxOf reads the staged events of one type for a workspace (fixture grant on the clone only: draqen_app has INSERT, not SELECT, on outbox).
func (r *rig) outboxOf(t *testing.T, ws uuid.UUID, typ string) (out []map[string]any) {
	t.Helper()
	r.d.OwnerExec(t, `GRANT SELECT ON outbox TO draqen_app`)
	err := r.dbh.Read(r.ctx(ws), func(ctx context.Context, q db.Querier) error {
		rows, err := q.Query(ctx, `SELECT envelope FROM outbox WHERE workspace_id = $1 AND type = $2 ORDER BY seq, created_at`, ws, typ)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSetResolveResetRoundTrip(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_edit_window_minutes"
	if res, err := r.read(wsA, k, settings.Context{}); err != nil || res.Source.Scope != "default" || string(res.Value) != "15" {
		t.Fatalf("default: %+v %v", res, err)
	}
	for _, v := range []string{"30", "45"} {
		if err := r.set(wsA, k, v); err != nil {
			t.Fatal(err)
		}
	}
	res, err := r.read(wsA, k, settings.Context{})
	if err != nil || string(res.Value) != "45" || res.Source != (settings.Source{Scope: "workspace", ID: wsA}) || res.Inherited == nil || string(res.Inherited.Value) != "15" {
		t.Fatalf("after set: %+v %v", res, err)
	}
	ev := r.outboxOf(t, wsA, "setting.updated")
	if len(ev) != 2 {
		t.Fatalf("one event per change, got %d", len(ev))
	}
	p := ev[1]["payload"].(map[string]any)
	if p["key"] != k || p["old"] != float64(30) || p["new"] != float64(45) || p["scope_type"] != "workspace" || p["scope_id"] != wsA.String() {
		t.Fatalf("payload with old and new: %v", p)
	}
	if first := ev[0]["payload"].(map[string]any); first["old"] != nil || first["new"] != float64(30) {
		t.Fatalf("first write: old is null: %v", first)
	}
	if err := r.set(wsA, k, "45"); err != nil {
		t.Fatal(err)
	}
	if n := len(r.outboxOf(t, wsA, "setting.updated")); n != 2 {
		t.Fatalf("writing the same value emits nothing, events = %d", n)
	}
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		return r.eng.Reset(ctx, tx, wsA, k, settings.Source{Scope: "workspace", ID: wsA}, admin)
	}); err != nil {
		t.Fatal(err)
	}
	if res, _ = r.read(wsA, k, settings.Context{}); res.Source.Scope != "default" {
		t.Fatalf("reset returns to inherited: %+v", res)
	}
	ev = r.outboxOf(t, wsA, "setting.updated")
	if p = ev[2]["payload"].(map[string]any); len(ev) != 3 || p["new"] != nil || p["old"] != float64(45) {
		t.Fatalf("reset is new = null: %v", ev)
	}
}

// sensitive keys never put old or new into the event (events addenda 03).
func TestSensitiveKeyEventCarriesNoValues(t *testing.T) {
	r := newRig(t, nil)
	if err := r.set(wsA, "customers.visibility_mode", `"own"`); err != nil {
		t.Fatal(err)
	}
	p := r.outboxOf(t, wsA, "setting.updated")[0]["payload"].(map[string]any)
	if _, has := p["old"]; has || p["new"] != nil || p["changed"] != true {
		t.Fatalf("sensitive payload must carry key and changed only: %v", p)
	}
}

// RULE-18 write path on the real database: type, schema, instance_max and deferred scopes are refused and nothing is stored.
func TestSetRefusals(t *testing.T) {
	r := newRig(t, nil)
	if err := r.set(wsA, "comments.allow_threads", `"yes"`); err == nil {
		t.Fatal("wrong type stored")
	}
	if err := r.set(wsA, "files.max_upload_bytes", `9437185`); err == nil {
		t.Fatal("above the instance cap stored")
	}
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		return r.eng.Set(ctx, tx, wsA, "comments.allow_threads", settings.Source{Scope: "team", ID: admin}, []byte(`false`), admin)
	})
	var pg *pgconn.PgError
	if !errors.Is(err, settings.ErrScopeDeferred) || !errors.As(err, &pg) || pg.Code != "0A000" {
		t.Fatalf("team scope: %v", err)
	}
	if res, _ := r.read(wsA, "comments.allow_threads", settings.Context{}); res.Source.Scope != "default" {
		t.Fatalf("a refused write left a row: %+v", res)
	}
}
