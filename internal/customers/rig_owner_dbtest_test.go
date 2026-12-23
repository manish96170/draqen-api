//go:build dbtest

package customers_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// owner runs statements as the schema owner with the workspace GUC set; :WS: is replaced by the workspace id (literal statements built from uuids only).
func (r *rig) owner(t *testing.T, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false);\n"+strings.ReplaceAll(sql, ":WS:", r.ws.String()))
}

// ownerInt runs sql as the schema owner and scans one int.
func (r *rig) ownerInt(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// second seeds another workspace (two tiers, one customer named name) in the SAME database and returns its id, its tier and its customer.
func (r *rig) second(t *testing.T, tag, name string) (ws, tier, cust uuid.UUID) {
	t.Helper()
	ws, tier, cust = uid(tag), uid("t1/"+tag), uid("c/"+tag)
	r.tdb.OwnerExec(t, strings.NewReplacer(":WS:", ws.String(), ":T1:", tier.String(), ":T2:", uid("t2/"+tag).String()).Replace(seedTmpl)+
		"INSERT INTO customers (id, workspace_id, name, slug) VALUES ('"+cust.String()+"', '"+ws.String()+"', '"+name+"', '"+customers.Slugify(name)+"');")
	return ws, tier, cust
}

// deadline is the rig context with a 30 s query deadline, so a broken lock never hangs a test until the package timeout.
func deadline(t *testing.T, r *rig) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(r.ctx, 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func newLockRig2(t *testing.T, tag string, pe map[string][]authz.Cell) *lockRig {
	t.Helper()
	l := newLockRigWith(t, newRig(t, tag, pe))
	return l
}

func (r *rig) visFor(az authz.Authorizer, ld *loader) visibility.Composer {
	return visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil))
}

func (r *rig) entFor() entitlements.Service {
	return &testkit.Entitlements{Keys: map[string]bool{"customers": true}}
}

// ownerConn is an owner connection with the workspace GUC set.
func (r *rig) ownerConn(t *testing.T) *pgx.Conn {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	return cn
}
