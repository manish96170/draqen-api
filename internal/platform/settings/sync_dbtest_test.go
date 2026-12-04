//go:build dbtest

package settings_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// registry upsert is idempotent: the first run inserts every key, the second changes nothing.
func TestSyncIsIdempotent(t *testing.T) {
	r := newRig(t, nil)
	res := r.syncAs(t, r.reg, t0)
	if res.Inserted != 0 || res.Updated != 0 || res.Unchanged != len(r.reg.All()) || res.Deprecated != 0 {
		t.Fatalf("second run must change nothing: %+v", res)
	}
}

// the role of the connection decides: draqen_app holds SELECT only on setting_defs (U96), so SyncAs fails closed with a named error.
func TestSyncFailsClosedWithoutTheGrant(t *testing.T) {
	r := newRig(t, nil)
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		_, err := settings.SyncAs(ctx, tx, r.reg, t0)
		return err
	})
	if !errors.Is(err, settings.ErrRegistryWriteDenied) {
		t.Fatalf("want ErrRegistryWriteDenied, got %v", err)
	}
	var n int
	if err := r.d.Pool().QueryRow(bg, `SELECT count(*) FROM setting_defs`).Scan(&n); err != nil || n != len(r.reg.All()) {
		t.Fatalf("the earlier sync left %d rows, err %v", n, err)
	}
}

func (r *rig) defRow(t *testing.T, key string) (lockable bool, def string, dep *time.Time, n int) {
	t.Helper()
	err := r.d.Pool().QueryRow(bg, `SELECT count(*) FROM setting_defs WHERE key = $1`, key).Scan(&n)
	if err == nil && n > 0 {
		err = r.d.Pool().QueryRow(bg, `SELECT lockable, default_value::text, deprecated_at FROM setting_defs WHERE key = $1`, key).Scan(&lockable, &def, &dep)
	}
	if err != nil {
		t.Fatal(err)
	}
	return
}

// New keys are inserted, changed metadata is updated, a key that left the registry gets deprecated_at (never deleted) and loses it when it returns.
func TestSyncInsertsUpdatesAndDeprecates(t *testing.T) {
	r := newRig(t, nil)
	one := func(lockable bool, def string) settings.Registry {
		e := `[{"key":"sync.probe","category":"probe","value_type":"bool","json_schema":{"type":"boolean"},"default_value":` + def + `,"scopes":["workspace"],"lockable":` + strconv.FormatBool(lockable) + `}]`
		reg, err := settings.Load(fstest.MapFS{"p.json": {Data: []byte(e)}})
		if err != nil {
			t.Fatal(err)
		}
		return reg
	}
	run := func(reg settings.Registry, at time.Time) settings.SyncResult {
		return r.syncAs(t, reg, at)
	}
	if res := run(one(true, "false"), t0); res.Inserted != 1 || res.Deprecated != len(r.reg.All()) || res.Updated != 0 {
		t.Fatalf("a registry of one new key deprecates the others: %+v", res)
	}
	if _, _, dep, n := r.defRow(t, "csat.enabled"); n != 1 || dep == nil || !dep.Equal(t0) {
		t.Fatalf("removed key must be deprecated, not deleted: n=%d dep=%v", n, dep)
	}
	if res := run(one(false, "true"), t0.Add(time.Hour)); res.Updated != 1 || res.Inserted != 0 || res.Deprecated != 0 {
		t.Fatalf("changed metadata is an update: %+v", res)
	}
	if lock, def, _, _ := r.defRow(t, "sync.probe"); lock || def != "true" {
		t.Fatalf("update not applied: lockable=%v default=%s", lock, def)
	}
	if res := run(r.reg, t0.Add(2*time.Hour)); res.Inserted != 0 || res.Updated != len(r.reg.All()) || res.Deprecated != 1 {
		t.Fatalf("returning keys are revived (deprecated_at cleared), the probe is deprecated: %+v", res)
	}
	if _, _, dep, _ := r.defRow(t, "csat.enabled"); dep != nil {
		t.Fatal("a returning key must lose deprecated_at")
	}
}

// The deploy-time path: the owner syncs, the tenant role sees the rows and still cannot change them, and the owner path needs no grant to any runtime role.
func TestSyncAsOwnerNeedsNoRuntimeGrant(t *testing.T) {
	r := newRig(t, nil)
	var n int
	var priv bool
	err := r.dbh.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM setting_defs`).Scan(&n); err != nil {
			return err
		}
		return q.QueryRow(ctx, `SELECT has_table_privilege('draqen_app', 'setting_defs', 'INSERT,UPDATE,DELETE') OR has_table_privilege('draqen_system', 'setting_defs', 'SELECT,INSERT,UPDATE,DELETE')`).Scan(&priv)
	})
	if err != nil || n != len(r.reg.All()) || priv {
		t.Fatalf("rows seen by the tenant %d (want %d), runtime write privilege %v, err %v", n, len(r.reg.All()), priv, err)
	}
	if res := r.syncAs(t, r.reg, t0); res.Unchanged != n || res.Inserted+res.Updated+res.Deprecated != 0 {
		t.Fatalf("the owner's second run changes nothing: %+v", res)
	}
}
