package testkit

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// RowQuerier is satisfied by *pgx.Conn, *pgxpool.Pool and pgx.Tx.
type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

//go:embed sql/app_role_check.sql
var appRoleSQL string

// ErrPrivilegedRole: the connection is not the plain draqen_app role. The test database never serves a privileged session.
var ErrPrivilegedRole = errors.New("testdb: connection is not the unprivileged draqen_app role")

// CheckAppRole refuses (fail closed, also on any query error) a session that is not draqen_app, or that is a superuser, has BYPASSRLS,
// owns a relation or the database, or is a member of a privileged role (it could SET ROLE to it).
func CheckAppRole(ctx context.Context, q RowQuerier) error {
	var cur, sess string
	var super, bypass, owns, ownsDB, member bool
	if err := q.QueryRow(ctx, appRoleSQL).Scan(&cur, &sess, &super, &bypass, &owns, &ownsDB, &member); err != nil {
		return ErrPrivilegedRole
	}
	if cur != roleApp || sess != roleApp || super || bypass || owns || ownsDB || member {
		return ErrPrivilegedRole
	}
	return nil
}

//go:embed sql/tenant_rls_check.sql
var tenantRLSSQL string

// CheckTenantRLS fails when any table with a workspace_id column (partitions included) lacks ENABLE and FORCE ROW LEVEL SECURITY
// (testing-strategy section 2). A query error fails too.
func (d *TestDB) CheckTenantRLS(ctx context.Context) error {
	rows, err := d.pool.Query(ctx, tenantRLSSQL)
	if err != nil {
		return errors.New("testdb: RLS check query failed")
	}
	defer rows.Close()
	var bad []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return errors.New("testdb: RLS check scan failed")
		}
		bad = append(bad, n)
	}
	if rows.Err() != nil {
		return errors.New("testdb: RLS check failed")
	}
	if len(bad) > 0 {
		return fmt.Errorf("testdb: tenant tables without FORCE ROW LEVEL SECURITY: %s", strings.Join(bad, ", "))
	}
	return nil
}
