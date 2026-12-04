//go:build dbtest

package settings_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

var errRollback = errors.New("rollback")

// Item 59: a write that rolls back leaves no row, no event and no epoch mark; a writing transaction sees its own change and never fills the cache.
func TestRollbackLeavesNothingAndWritingTxDoesNotPoisonTheCache(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	if _, err := r.read(wsA, k, settings.Context{}); err != nil { // fill the cache: default true
		t.Fatal(err)
	}
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := r.eng.Set(ctx, tx, wsA, k, settings.Source{Scope: "workspace", ID: wsA}, []byte(`false`), admin); err != nil {
			return err
		}
		res, err := r.eng.Resolve(ctx, tx, wsA, k, settings.Context{})
		if err != nil || string(res.Value) != "false" {
			t.Errorf("a writing tx must see its own change: %+v %v", res, err)
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	if res, _ := r.read(wsA, k, settings.Context{}); string(res.Value) != "true" || res.Source.Scope != "default" {
		t.Fatalf("rolled back change visible: %+v", res)
	}
	if n := len(r.outboxOf(t, wsA, "setting.updated")); n != 0 {
		t.Fatalf("rolled back change emitted %d events", n)
	}
}

// Cache coherence: a committed Set is visible to the next read at once (epoch and invalidation), and a change made through another engine (another
// instance) shows up only after Invalidate or the TTL.
func TestCacheCoherenceAcrossInstances(t *testing.T) {
	r := newRig(t, nil)
	other, err := settings.New(settings.Deps{Registry: r.reg, Clock: r.clk, TTL: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	const k = "comments.allow_threads"
	readOther := func() string {
		var v string
		err := r.dbh.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
			res, err := other.Resolve(ctx, q, wsA, k, settings.Context{})
			v = string(res.Value)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if readOther() != "true" {
		t.Fatal("default")
	}
	if res, _ := r.read(wsA, k, settings.Context{}); string(res.Value) != "true" { // fills this instance's cache
		t.Fatal("default")
	}
	if err := r.set(wsA, k, `false`); err != nil {
		t.Fatal(err)
	}
	if res, _ := r.read(wsA, k, settings.Context{}); string(res.Value) != "false" {
		t.Fatalf("the writing instance sees its commit at once: %+v", res)
	}
	if readOther() != "true" {
		t.Fatal("another instance serves its cached map until invalidated or expired")
	}
	other.Invalidate(wsA)
	if readOther() != "false" {
		t.Fatal("Invalidate (events-config consumer) must drop the map")
	}
	if err := r.set(wsA, k, `true`); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(30 * time.Second)
	if readOther() != "true" {
		t.Fatal("the TTL bounds staleness")
	}
}

// DeleteScope: rows of a removed team go with it, the cache is dropped and the next read falls back. Team rows cannot be written through the
// service yet (U96), so the fixture inserts them as the table owner with the guard trigger off in this disposable clone.
func TestDeleteScopeDropsRowsAndCache(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	team := settings.Source{Scope: "team", ID: admin}
	r.d.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+wsA.String()+`', false); ALTER TABLE settings DISABLE TRIGGER settings_guard;
 INSERT INTO settings (workspace_id, scope_type, scope_id, key, value) VALUES ('`+wsA.String()+`', 'team', '`+admin.String()+`', '`+k+`', 'false');
 ALTER TABLE settings ENABLE TRIGGER settings_guard`)
	c := settings.Context{TeamID: admin}
	if res, err := r.read(wsA, k, c); err != nil || res.Source != (settings.Source{Scope: "team", ID: admin}) || string(res.Value) != "false" {
		t.Fatalf("team row resolves: %+v %v", res, err)
	}
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		return r.eng.DeleteScope(ctx, tx, wsA, "team", team.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if res, _ := r.read(wsA, k, c); res.Source.Scope != "default" || string(res.Value) != "true" {
		t.Fatalf("after DeleteScope the cached team row must be gone: %+v", res)
	}
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		return r.eng.DeleteScope(ctx, tx, wsA, "team", team.ID)
	}); err != nil {
		t.Fatalf("deleting nothing is not an error: %v", err)
	}
}
