//go:build dbtest

package settings_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

func (r *rig) lock(ws uuid.UUID, key settings.Key, on bool) error {
	return r.tx(ws, func(ctx context.Context, tx db.Tx) error {
		return r.eng.Lock(ctx, tx, ws, key, settings.Source{Scope: "workspace", ID: ws}, on, admin)
	})
}

func TestLockUnlockEventsAndResolution(t *testing.T) {
	r := newRig(t, nil)
	const k = "prefs.default.theme"
	if err := r.set(wsA, k, `"dark"`); err != nil {
		t.Fatal(err)
	}
	if err := r.lock(wsA, k, true); err != nil {
		t.Fatal(err)
	}
	res, err := r.read(wsA, k, settings.Context{})
	if err != nil || !res.Locked || res.LockedAt == nil || res.LockedAt.Scope != "workspace" || string(res.Value) != `"dark"` {
		t.Fatalf("locked: %+v %v", res, err)
	}
	if err := r.lock(wsA, k, true); err != nil {
		t.Fatal(err)
	}
	if n := len(r.outboxOf(t, wsA, "setting.locked")); n != 1 {
		t.Fatalf("locking twice emits once, got %d", n)
	}
	var seen error
	err = r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		seen = r.eng.Reset(ctx, tx, wsA, k, settings.Source{Scope: "workspace", ID: wsA}, admin)
		return nil
	})
	var le *settings.Error
	if !errors.As(seen, &le) || le.Code != settings.CodeLocked || le.Status != 409 || le.LockedAt == nil {
		t.Fatalf("reset of a locked row is 409 setting_locked with locked_at: %v (tx %v)", seen, err)
	}
	if err := r.lock(wsA, k, false); err != nil {
		t.Fatal(err)
	}
	if res, _ = r.read(wsA, k, settings.Context{}); res.Locked {
		t.Fatal("still locked")
	}
	if n := len(r.outboxOf(t, wsA, "setting.unlocked")); n != 1 {
		t.Fatalf("unlock events = %d", n)
	}
	p := r.outboxOf(t, wsA, "setting.locked")[0]["payload"].(map[string]any)
	if p["key"] != k || p["ignored_override_count"] != float64(0) {
		t.Fatalf("locked payload: %v", p)
	}
}

func TestLockRefusals(t *testing.T) {
	r := newRig(t, nil)
	err := r.lock(wsA, "comments.allow_threads", true) // lockable by default
	if err != nil {
		t.Fatal(err)
	}
	err = r.lock(wsA, "issues.max_sub_issue_depth", true)
	var e *settings.Error
	if !errors.As(err, &e) || e.Fields[0].Code != "not_lockable" {
		t.Fatalf("not lockable: %v", err)
	}
	if err = r.lock(wsA, "csat.enabled", false); err == nil {
		t.Fatal("csat.enabled needs entitlements and none are configured: must fail closed")
	}
	if res, _ := r.read(wsA, "comments.allow_threads", settings.Context{}); !res.Locked || string(res.Value) != "true" {
		t.Fatalf("locking an unset key stores the default and locks it: %+v", res)
	}
}

// Concurrent writers of one row serialise on the row lock: every version appears once, no update is lost, and exactly one lock event is staged.
func TestConcurrentWritersAndLockers(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_edit_window_minutes"
	if err := r.set(wsA, k, "1"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 2; i <= 21; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); errs <- r.set(wsA, k, strconv.Itoa(i)) }()
		go func() { defer wg.Done(); errs <- r.lock(wsA, "prefs.default.theme", true) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var v, n int
	err := r.dbh.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT version, (SELECT count(*) FROM settings WHERE workspace_id = $1 AND key = 'prefs.default.theme') FROM settings WHERE workspace_id = $1 AND key = $2`, wsA, k).Scan(&v, &n)
	})
	if err != nil || v != 21 || n != 1 {
		t.Fatalf("version %d (want 21: 20 distinct writes after the first), lock rows %d, err %v", v, n, err)
	}
	ev := r.outboxOf(t, wsA, "setting.updated")
	olds := map[any]bool{}
	for _, e := range ev {
		olds[e["payload"].(map[string]any)["old"]] = true
	}
	if len(ev) != 21 || len(olds) != 21 {
		t.Fatalf("one event per write and each old is the previous new: events %d, distinct old values %d", len(ev), len(olds))
	}
	if got := len(r.outboxOf(t, wsA, "setting.locked")); got != 1 {
		t.Fatalf("20 concurrent lock calls stage exactly one event, got %d", got)
	}
}
