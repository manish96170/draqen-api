//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// overrides: columns whose CHECK constraint a type-based value would violate. Everything else is generated from the column type.
var overrides = map[string]map[string]string{
	"public.daily_issue_stats_default":       {"lead_time_hist": "array_fill(0, ARRAY[16])", "cycle_time_hist": "array_fill(0, ARRAY[16])", "priority": "0", "status_category": "'backlog'"},
	"public.sla_stats_daily_default":         {"elapsed_hist": "array_fill(0, ARRAY[32])", "priority": "0", "metric": "'resolution'"},
	"public.change_log":                      {"action": "'create'"},
	"public.audit_log":                       {"actor_type": "'system'", "category": "'config'", "payload_hash": "decode('00', 'hex')"},
	"public.audit_chain_heads":               {"last_hash": "decode(repeat('00', 32), 'hex')", "last_seq": "{n}"},
	"public.audit_anchors":                   {"seq_from": "{n} + 1", "seq_to": "{n} + 1", "row_count": "1", "root_hash": "decode(repeat('00', 32), 'hex')", "prev_anchor_hash": "decode(repeat('00', 32), 'hex')", "status": "'written'"},
	"public.api_usage_hourly":                {"credential_kind": "'api_key'", "hour": "date_trunc('hour', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'"},
	"public.usage_counters":                  {"metric": "'api_requests'", "kind": "'counter'", "period_start": "current_date", "dimension": "md5(random()::text)"},
	"public.rate_limit_buckets":              {"subject_kind": "'user'"},
	"public.rate_limit_overrides":            {"subject_kind": "'workspace'", "subject_id": "gen_random_uuid()"},
	"public.workspace_entitlement_overrides": {"feature_key": "(SELECT key FROM public.feature_registry ORDER BY key OFFSET {n} LIMIT 1)"},
	"public.user_cursors":                    {"user_id": "'" + suiteUser + "'::uuid"},
	"public.config_drafts":                   {"domain": "'fields'", "status": "'discarded'", "base_version": "0", "version": "1", "published_version_id": "NULL"},
	"public.config_versions":                 {"domain": "'fields'", "source": "'publish'", "version": "{n} + 1"},
	"public.retention_policies":              {"target": "'closed_issue_archive'", "team_id": "gen_random_uuid()", "retention_days": "90", "target_configurable": "true", "action": "'archive'"},
	"public.purge_runs":                      {"target": "'outbox'", "mode": "'estimate'", "kind": "'age'", "status": "'queued'", "job_id": "NULL"},
	"public.audit_sinks":                     {"kind": "'s3'", "min_level": "'log'", "filter_restricted": "'drop'"},
	"public.audit_verifications":             {"status": "'ok'", "seq_from": "1", "seq_to": "2"},
	"public.billing_events":                  {"kind": "'seat_added'", "status": "'pending'"},
	"public.glossaries":                      {"scope": "'team'", "team_id": "gen_random_uuid()", "customer_id": "NULL", "version": "1"},
	"public.invoices":                        {"status": "'draft'"},
	"public.seat_snapshots":                  {"day": "current_date - {n}", "seat_policy": "'internal_only'"},
	"public.subscriptions":                   {"billing_provider": "'manual'", "status": "'canceled'", "plan_key": "'free'", "interval": "'month'"},
	"public.translation_cache":               {"key": "decode(md5(random()::text), 'hex')", "segment_kind": "'block'"},
	"public.translation_providers":           {"provider": "'deepl'", "status": "'ok'", "priority": "100"},
	"public.voucher_redemptions":             {"voucher_id": "'ffffffff-0000-4000-8000-000000000112'::uuid", "status": "'active'", "discount_id": "NULL"},
	"public.workspace_discounts":             {"source": "'manual'", "voucher_redemption_id": "NULL", "kind": "'free_months'", "scope": "'plan'", "currency": "NULL", "created_by_type": "'user'", "ends_at": "NULL"},
	"public.rules":                           {"kind": "'automation'", "managed_by_type": "NULL", "pause_reason": "NULL", "trigger_type": "'schedule'", "config_version_id": "NULL", "run_as_type": "'system'", "run_as_role_id": "NULL", "auto_disable_after": "10", "max_chain_depth": "NULL", "created_by_type": "'user'", "version": "1", "published_version_no": "0", "consecutive_failures": "0", "step_count": "0", "action_count": "0"},
	"public.integrations":                    {"type": "'github'", "scope_type": "'workspace'", "team_id": "NULL", "variant": "'cloud'", "base_url": "NULL", "auth_method": "'token'", "status": "'connected'", "version": "1", "error_count_24h": "0"},
	"public.integration_event_receipts":      {"status": "'processed'", "payload_sha256": "decode(repeat('00', 32), 'hex')"},
	"public.rule_scope_items":                {"scope_type": "'team'"},
	"public.rule_references":                 {"ref_type": "'status'"},
	"public.rule_stats_daily":                {"day": "current_date - {n}"},
	"public.rule_runs":                       {"actor_type": "'system'", "caused_by_actor_type": "NULL", "status": "'applied'", "skip_reason": "NULL", "duration_ms": "1"},
	"public.rule_run_actions":                {"status": "'applied'", "duration_ms": "1"},
	"public.settings":                        {"scope_type": "'workspace'", "scope_id": "$1::uuid", "key": "'sec.probe.{n}'", "value": "'1'::jsonb", "version": "1"},
	"public.usage_events":                    {"kind": "'warning_80'", "behavior": "'paused'"},
	"public.idempotency_keys":                {"state": "'in_progress'"},
	"public.workspace_plans":                 {"source": "'manual'", "status": "'active'", "seat_policy": "'all_active_humans'", "billing_cycle": "'month'", "plan_key": "'free'", "seats": "1"},
	"public.jobs": {"queue": "(SELECT queue FROM public.job_kinds ORDER BY key LIMIT 1)", "kind": "(SELECT key FROM public.job_kinds ORDER BY key LIMIT 1)",
		"state": "'queued'", "backoff_s": "30"},
}

var genByType = map[string]string{
	"uuid": "gen_random_uuid()", "text": "md5(random()::text)", "varchar": "md5(random()::text)", "int2": "1", "int4": "(random() * 1e9)::int",
	"int8": "(random() * 1e12)::bigint", "bool": "false", "timestamptz": "now()", "timestamp": "now()", "date": "current_date",
	"jsonb": "'{}'::jsonb", "json": "'{}'::json", "_text": "'{}'::text[]", "_uuid": "'{}'::uuid[]", "bytea": "decode('00', 'hex')",
	"inet": "'127.0.0.1'::inet", "numeric": "1", "float8": "1", "interval": "'1 second'::interval",
}

const columnsSQL = `SELECT a.attname, t.typname, a.attnotnull AND NOT a.atthasdef AND a.attgenerated = '' AND a.attidentity = '',
 NOT a.attnotnull, a.attgenerated = '' AND a.attidentity <> 'a'
 FROM pg_attribute a JOIN pg_type t ON t.oid = a.atttypid WHERE a.attrelid = $1 AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`

type column struct {
	name, typ                  string
	required, nullable, insert bool
}

func columnsOf(ctx context.Context, e env, t table) ([]column, error) {
	rows, err := e.pool.Query(ctx, columnsSQL, t.OID)
	if err != nil {
		return nil, fmt.Errorf("%s: columns query failed (%s)", t.full(), state(err))
	}
	var cols []column
	err = each(rows, func() error {
		var c column
		if err := rows.Scan(&c.name, &c.typ, &c.required, &c.nullable, &c.insert); err != nil {
			return err
		}
		cols = append(cols, c)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: columns read failed (%s)", t.full(), state(err))
	}
	return cols, nil
}

// shape is one row layout of the generated fixtures. kind 0: only the required columns (nullable and defaulted ones left to PostgreSQL);
// 1: every nullable column explicitly NULL; 2: every insertable column filled; 3: all filled except nullable column col; 4: only col
// filled, the other nullable columns NULL. A policy that is safe for one layout can leak another, and a sample is not a proof: the
// policy model in structure() is the primary guard, these layouts are what the behaviour adds.
type shape struct {
	kind int
	col  string
	idx  int // position in the list of shapes: {n} in an override, so a unique column gets a distinct value per layout
}

const maxNullable = 3

// shapesOf lists the layouts for a table: three general ones and, per nullable column (up to maxNullable), the two mixed ones.
func shapesOf(cols []column) []shape {
	out := []shape{{0, "", 0}, {1, "", 1}, {2, "", 2}}
	n := 0
	for _, c := range cols {
		if c.nullable && c.insert && c.name != "workspace_id" && n < maxNullable {
			out, n = append(out, shape{3, c.name, len(out)}, shape{4, c.name, len(out) + 1}), n+1
		}
	}
	return out
}

// insertSQL builds one INSERT: workspace_id is $1, the partition key is the literal ts, other columns follow the shape.
func insertSQL(cols []column, t table, ts string, sh shape) (string, error) {
	var names, vals []string
	for _, c := range cols {
		v, ov := overrides[t.full()][c.name]
		switch {
		case !c.insert:
			continue
		case c.name == "workspace_id":
			v = "$1::uuid"
		case c.name == t.key && ts != "":
			v = "'" + ts + "'::timestamptz"
		case ov:
			v = strings.ReplaceAll(v, "{n}", strconv.Itoa(sh.idx))
		case c.nullable && (sh.kind == 1 || (sh.kind == 3 && c.name == sh.col) || (sh.kind == 4 && c.name != sh.col)):
			v = "NULL"
		case c.required || sh.kind >= 2:
			if v = genByType[c.typ]; v == "" {
				if !c.required {
					continue
				}
				return "", fmt.Errorf("%s: no generator for column %s of type %s (add an override)", t.full(), c.name, c.typ)
			}
		default:
			continue
		}
		names, vals = append(names, pgx.Identifier{c.name}.Sanitize()), append(vals, v)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("%s: no insertable column", t.full())
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", t.q(), strings.Join(names, ", "), strings.Join(vals, ", ")), nil
}
