//go:build dbtest

package security

import "context"

// seedPrereq lists registry rows a generated seed of a tenant table needs through a foreign key. The app role cannot write the registry,
// so the declared owner step inserts it once before the seeds of the table (never a tenant row, never a row of the table under test).
var seedPrereq = map[string]string{
	"public.voucher_redemptions": `INSERT INTO public.vouchers (id, code, kind, value, scope, created_by_id) VALUES ('ffffffff-0000-4000-8000-000000000112', 'U112-PROBE', 'percent', 10, 'plan', '00000000-0000-0000-0000-0000000000c9') ON CONFLICT (id) DO NOTHING`,
	"public.settings":            `INSERT INTO public.setting_defs (key, category, value_type, json_schema, default_value, scopes) SELECT 'sec.probe.' || g, 'probe', 'json', '{}'::jsonb, '{}'::jsonb, '{workspace}'::text[] FROM generate_series(0, 63) g ON CONFLICT (key) DO NOTHING`,
}

func seedPrerequisites(ctx context.Context, e env, name string) error {
	if q := seedPrereq[name]; q != "" {
		return ownerAs(e, wsA, q)
	}
	return nil
}
