package partitions

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// A partition is a separate relation: it carries no privilege of its own, so every one is granted exactly what its parent holds, table and column level
// (tests/roles TestNewPartitionWithoutGrantsIsListed shows the gap). Only the owner's own entry is skipped.
const (
	tableACLSQL = `SELECT coalesce(r.rolname, 'PUBLIC'), a.privilege_type, a.is_grantable FROM pg_class c
  CROSS JOIN LATERAL aclexplode(c.relacl) a LEFT JOIN pg_roles r ON r.oid = a.grantee WHERE c.oid = $1::regclass AND a.grantee <> c.relowner ORDER BY 1, 2`
	columnACLSQL = `SELECT at.attname, coalesce(r.rolname, 'PUBLIC'), a.privilege_type, a.is_grantable FROM pg_attribute at
  CROSS JOIN LATERAL aclexplode(at.attacl) a LEFT JOIN pg_roles r ON r.oid = a.grantee
  WHERE at.attrelid = $1::regclass AND at.attnum > 0 AND NOT at.attisdropped AND a.grantee <> (SELECT relowner FROM pg_class WHERE oid = $1::regclass) ORDER BY 1, 2, 3`
)

type grant struct {
	column, role, priv string
	option             bool
}

// apply issues one GRANT on child. The parents hold plain SELECT, INSERT, UPDATE and DELETE grants to named roles; anything else (PUBLIC, a grant option, another
// privilege) is refused instead of being copied blindly, so a new kind of grant is a decision and not an accident.
func (g grant) apply(ctx context.Context, tx pgx.Tx, partition string) error {
	if g.option || g.role == "PUBLIC" {
		return fmt.Errorf("the parent grants %s to %s with grant option %v: not copied", g.priv, g.role, g.option)
	}
	child, role, col := pgx.Identifier{"public", partition}, pgx.Identifier{g.role}, pgx.Identifier{g.column}
	switch {
	case g.column == "" && g.priv == "SELECT":
		return exec(ctx, tx, "GRANT SELECT ON "+child.Sanitize()+" TO "+role.Sanitize())
	case g.column == "" && g.priv == "INSERT":
		return exec(ctx, tx, "GRANT INSERT ON "+child.Sanitize()+" TO "+role.Sanitize())
	case g.column == "" && g.priv == "UPDATE":
		return exec(ctx, tx, "GRANT UPDATE ON "+child.Sanitize()+" TO "+role.Sanitize())
	case g.column == "" && g.priv == "DELETE":
		return exec(ctx, tx, "GRANT DELETE ON "+child.Sanitize()+" TO "+role.Sanitize())
	case g.priv == "SELECT":
		return exec(ctx, tx, "GRANT SELECT ("+col.Sanitize()+") ON "+child.Sanitize()+" TO "+role.Sanitize())
	case g.priv == "INSERT":
		return exec(ctx, tx, "GRANT INSERT ("+col.Sanitize()+") ON "+child.Sanitize()+" TO "+role.Sanitize())
	case g.priv == "UPDATE":
		return exec(ctx, tx, "GRANT UPDATE ("+col.Sanitize()+") ON "+child.Sanitize()+" TO "+role.Sanitize())
	}
	return fmt.Errorf("the parent grants %s (column %q) to %s: not copied", g.priv, g.column, g.role)
}

func readGrants(ctx context.Context, tx pgx.Tx, parent string) ([]grant, error) {
	var out []grant
	table := func(r pgx.Rows) (err error) {
		var g grant
		if err = r.Scan(&g.role, &g.priv, &g.option); err == nil {
			out = append(out, g)
		}
		return err
	}
	column := func(r pgx.Rows) (err error) {
		var g grant
		if err = r.Scan(&g.column, &g.role, &g.priv, &g.option); err == nil {
			out = append(out, g)
		}
		return err
	}
	if err := eachRow(ctx, tx, tableACLSQL, []any{parent}, table); err != nil {
		return nil, err
	}
	err := eachRow(ctx, tx, columnACLSQL, []any{parent}, column)
	return out, err
}

// copyGrants grants child every table and column privilege of parent (a qualified name); the lists are read first, then written.
func copyGrants(ctx context.Context, tx pgx.Tx, parent, child string) error {
	gs, err := readGrants(ctx, tx, parent)
	if err != nil {
		return err
	}
	for _, g := range gs {
		if err := g.apply(ctx, tx, child); err != nil {
			return err
		}
	}
	return nil
}
