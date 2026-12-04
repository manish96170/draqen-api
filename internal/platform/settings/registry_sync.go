package settings

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrRegistryWriteDenied: the role of the connection cannot write setting_defs. setting_defs is instance-only; the U96 migration grants a tenant
// role SELECT only and draqen_system nothing (data-model 01 4.5), and F00 8.7 says the upsert runs as draqen_system: the two do not agree yet
// (owner question). Sync therefore fails closed and names the missing privilege; it never switches role and never widens a grant.
var ErrRegistryWriteDenied = errors.New("settings: the connection role cannot write setting_defs (needs INSERT and UPDATE; grant owner decision pending)")

// errEmptyRegistry: an empty registry would deprecate every key; it is refused, not applied.
var errEmptyRegistry = errors.New("settings: refusing to sync an empty registry")

// SyncResult counts what one Sync changed; a second run over the same registry reports only Unchanged.
type SyncResult struct{ Inserted, Updated, Deprecated, Unchanged int }

const (
	canWriteSQL = `SELECT has_table_privilege(current_user, 'setting_defs', 'INSERT') AND has_table_privilege(current_user, 'setting_defs', 'UPDATE')`
	upsertSQL   = `INSERT INTO setting_defs AS t (key, category, value_type, json_schema, default_value, scopes, inherit_group, lockable, writer, affects_authz,
   min_plan, feature_key, is_sensitive, instance_max, since_version, deprecated_at)
 SELECT u.key, u.category, u.value_type, u.json_schema::jsonb, u.default_value::jsonb, string_to_array(u.scopes, ','), nullif(u.inherit_group, ''), u.lockable,
   u.writer, u.affects_authz, nullif(u.min_plan, ''), nullif(u.feature_key, ''), u.is_sensitive, nullif(u.instance_max, '')::jsonb, nullif(u.since_version, ''), NULL
 FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[], $8::boolean[], $9::text[], $10::boolean[], $11::text[], $12::text[],
   $13::boolean[], $14::text[], $15::text[]) AS u(key, category, value_type, json_schema, default_value, scopes, inherit_group, lockable, writer, affects_authz,
   min_plan, feature_key, is_sensitive, instance_max, since_version) ORDER BY u.key
 ON CONFLICT (key) DO UPDATE SET category = EXCLUDED.category, value_type = EXCLUDED.value_type, json_schema = EXCLUDED.json_schema,
   default_value = EXCLUDED.default_value, scopes = EXCLUDED.scopes, inherit_group = EXCLUDED.inherit_group, lockable = EXCLUDED.lockable,
   writer = EXCLUDED.writer, affects_authz = EXCLUDED.affects_authz, min_plan = EXCLUDED.min_plan, feature_key = EXCLUDED.feature_key,
   is_sensitive = EXCLUDED.is_sensitive, instance_max = EXCLUDED.instance_max, since_version = EXCLUDED.since_version, deprecated_at = NULL
 WHERE (t.category, t.value_type, t.json_schema, t.default_value, t.scopes, t.inherit_group, t.lockable, t.writer, t.affects_authz, t.min_plan,
   t.feature_key, t.is_sensitive, t.instance_max, t.since_version, t.deprecated_at)
   IS DISTINCT FROM (EXCLUDED.category, EXCLUDED.value_type, EXCLUDED.json_schema, EXCLUDED.default_value, EXCLUDED.scopes, EXCLUDED.inherit_group,
   EXCLUDED.lockable, EXCLUDED.writer, EXCLUDED.affects_authz, EXCLUDED.min_plan, EXCLUDED.feature_key, EXCLUDED.is_sensitive, EXCLUDED.instance_max,
   EXCLUDED.since_version, NULL)
 RETURNING (xmax = 0)`
	deprecateSQL = `UPDATE setting_defs SET deprecated_at = $2 WHERE deprecated_at IS NULL AND key <> ALL($1::text[])`
)

type syncCols struct {
	key, cat, vt, sch, def, scopes, grp, wr, plan, feat, max, since []string
	lock, authz, sens                                               []bool
}

func columns(reg Registry) syncCols {
	var c syncCols
	for _, d := range reg.All() {
		m := meta{writer: "workspace_admin"}
		if r, ok := reg.(*registry); ok {
			m = r.metas[d.Key]
		}
		c.key, c.cat, c.vt = append(c.key, string(d.Key)), append(c.cat, d.Category), append(c.vt, d.ValueType)
		c.sch, c.def = append(c.sch, string(d.Schema)), append(c.def, string(d.Default))
		c.scopes, c.grp = append(c.scopes, strings.Join(d.Scopes, ",")), append(c.grp, d.InheritGroup)
		c.lock, c.wr, c.authz = append(c.lock, d.Lockable), append(c.wr, m.writer), append(c.authz, m.affectsAuthz)
		c.plan, c.feat, c.sens = append(c.plan, m.minPlan), append(c.feat, d.FeatureKey), append(c.sens, d.Sensitive)
		c.max, c.since = append(c.max, string(d.InstanceMax)), append(c.since, m.sinceVersion)
	}
	return c
}

func denied(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "42501" {
		return fmt.Errorf("%w: %w", ErrRegistryWriteDenied, err)
	}
	return err
}

// SyncAs upserts reg into setting_defs through priv, an explicit privileged connection: new keys are inserted, changed metadata is updated (only
// rows that differ are written), a key that left the registry gets deprecated_at, and nothing is ever deleted. It is the deploy-time step of the
// registry (03 3.29: "a boot/migration step upserts it") and is meant to be run by the migration principal (the owner of setting_defs) in one
// transaction that the caller commits; no runtime role (draqen_app, draqen_system) holds the privilege and none is granted. The role is never
// switched here: the caller chooses the connection, and a connection without INSERT and UPDATE gets ErrRegistryWriteDenied before any write.
// Whether the boot should instead call a definer function that draqen_system may execute is an owner question (F00 8.7 against data-model 4.5).
func SyncAs(ctx context.Context, q db.Querier, reg Registry, now time.Time) (SyncResult, error) {
	var res SyncResult
	if len(reg.All()) == 0 {
		return res, errEmptyRegistry
	}
	var ok bool
	if err := queryRow(ctx, q, canWriteSQL).Scan(&ok); err != nil {
		return res, err
	}
	if !ok {
		return res, ErrRegistryWriteDenied
	}
	c := columns(reg)
	rows, done, err := queryRows(ctx, q, upsertSQL, c.key, c.cat, c.vt, c.sch, c.def, c.scopes, c.grp, c.lock, c.wr, c.authz, c.plan, c.feat, c.sens, c.max, c.since)
	if err != nil {
		return res, denied(err)
	}
	for rows.Next() {
		var inserted bool
		if err := rows.Scan(&inserted); err != nil {
			done()
			return res, err
		}
		if inserted {
			res.Inserted++
		} else {
			res.Updated++
		}
	}
	err = rows.Err()
	done()
	if err != nil {
		return res, denied(err)
	}
	tag, err := execSQL(ctx, q, deprecateSQL, c.key, now.UTC())
	if err != nil {
		return res, denied(err)
	}
	res.Deprecated = int(tag.RowsAffected())
	res.Unchanged = len(c.key) - res.Inserted - res.Updated
	return res, nil
}
