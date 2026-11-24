//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// overrides: columns whose CHECK constraint a type-based value would violate. Everything else is generated from the column type.
var overrides = map[string]map[string]string{
	"public.change_log": {"action": "'create'"},
	"public.audit_log":  {"actor_type": "'system'", "category": "'config'", "payload_hash": "decode('00', 'hex')"},
}

// exempt lists the relations without a workspace_id column, each with its reason. Any other relation without workspace_id fails the run,
// because it may be a tenant table keyed in a way the suite cannot see.
var exempt = map[string]string{
	"public.outbox_relay_state":  "relay leader and lag state of the process, no tenant data (data-model 06)",
	"public.partition_registry":  "partition inventory of the platform job, no tenant data (U80)",
	"platform.schema_migrations": "migration bookkeeping, the app role has no grant",
	"platform.app_releases":      "release table, read-only for the app role",
}

// deferred lists tenant tables the app role cannot seed, each with its reason; they are checked in the catalog but not by behaviour.
var deferred = map[string]string{}

var genByType = map[string]string{
	"uuid": "gen_random_uuid()", "text": "md5(random()::text)", "varchar": "md5(random()::text)", "int2": "1", "int4": "(random() * 1e9)::int",
	"int8": "(random() * 1e12)::bigint", "bool": "false", "timestamptz": "now()", "timestamp": "now()", "date": "current_date",
	"jsonb": "'{}'::jsonb", "json": "'{}'::json", "_text": "'{}'::text[]", "_uuid": "'{}'::uuid[]", "bytea": "decode('00', 'hex')",
	"inet": "'127.0.0.1'::inet", "numeric": "1", "float8": "1", "interval": "'1 second'::interval",
}

const columnsSQL = `SELECT a.attname, t.typname, a.attnotnull AND NOT a.atthasdef AND a.attgenerated = '' AND a.attidentity = ''
 FROM pg_attribute a JOIN pg_type t ON t.oid = a.atttypid WHERE a.attrelid = $1::regclass AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`

// insertSQL builds one INSERT for the table: workspace_id is $1, the partition key is the literal ts, other required columns are generated.
func insertSQL(ctx context.Context, e env, t table, ts string) (string, error) {
	rows, err := e.pool.Query(ctx, columnsSQL, t.q())
	if err != nil {
		return "", fmt.Errorf("%s: columns query failed (%s)", t.full(), state(err))
	}
	defer rows.Close()
	var cols, vals []string
	for rows.Next() {
		var name, typ string
		var required bool
		if err := rows.Scan(&name, &typ, &required); err != nil {
			return "", err
		}
		v, ov := overrides[t.full()][name]
		switch {
		case name == "workspace_id":
			v = "$1::uuid"
		case name == t.key && ts != "":
			v = "'" + ts + "'::timestamptz"
		case ov:
		case !required:
			continue
		default:
			if v = genByType[typ]; v == "" {
				return "", fmt.Errorf("%s: no generator for column %s of type %s (add an override)", t.full(), name, typ)
			}
		}
		cols, vals = append(cols, pgx.Identifier{name}.Sanitize()), append(vals, v)
	}
	if len(cols) == 0 {
		return "", fmt.Errorf("%s: no insertable column", t.full())
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", t.q(), strings.Join(cols, ", "), strings.Join(vals, ", ")), nil
}
