//go:build dbtest

package security

// u108Probes: the one-statement seeds of the F00-U108 child tables (a child row needs its parent row of the same workspace).
var u108Probes = map[string]seedProbe{
	"public.rule_schedules": {
		fks:     []string{"workspace_id,rule_id->rules(workspace_id,id)"},
		parent:  `INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES ('ffffffff-0000-4000-8000-0000000001d{N}', '{WS}', 'probe', 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9')`,
		child:   `INSERT INTO public.rule_schedules (rule_id, workspace_id, kind, interval_s) VALUES ('ffffffff-0000-4000-8000-0000000001d{N}', '{WS}', 'interval', 300)`,
		cleanup: `DELETE FROM public.rule_schedules WHERE rule_id = 'ffffffff-0000-4000-8000-0000000001d{N}'; DELETE FROM public.rules WHERE id = 'ffffffff-0000-4000-8000-0000000001d{N}'`,
	},
	"public.rule_references": {
		fks:     []string{"workspace_id,rule_id->rules(workspace_id,id)"},
		parent:  `INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES ('ffffffff-0000-4000-8000-0000000001e{N}', '{WS}', 'probe', 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9')`,
		child:   `INSERT INTO public.rule_references (workspace_id, rule_id, ref_type, ref_id, path) VALUES ('{WS}', 'ffffffff-0000-4000-8000-0000000001e{N}', 'status', gen_random_uuid(), '/a')`,
		cleanup: `DELETE FROM public.rule_references WHERE rule_id = 'ffffffff-0000-4000-8000-0000000001e{N}'; DELETE FROM public.rules WHERE id = 'ffffffff-0000-4000-8000-0000000001e{N}'`,
	},
	"public.rule_chain_visits": {
		fks:     []string{"workspace_id,rule_id->rules(workspace_id,id)"},
		parent:  `INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES ('ffffffff-0000-4000-8000-0000000001f{N}', '{WS}', 'probe', 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9')`,
		child:   `INSERT INTO public.rule_chain_visits (chain_id, rule_id, workspace_id, depth) VALUES (gen_random_uuid(), 'ffffffff-0000-4000-8000-0000000001f{N}', '{WS}', 0)`,
		cleanup: `DELETE FROM public.rule_chain_visits WHERE rule_id = 'ffffffff-0000-4000-8000-0000000001f{N}'; DELETE FROM public.rules WHERE id = 'ffffffff-0000-4000-8000-0000000001f{N}'`,
	},
	"public.rule_delays": {
		fks:     []string{"workspace_id,rule_id->rules(workspace_id,id)"},
		parent:  `INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES ('ffffffff-0000-4000-8000-00000000019{N}', '{WS}', 'probe', 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9')`,
		child:   `INSERT INTO public.rule_delays (id, workspace_id, rule_id, rule_version_no, run_id, run_created_at, step_id, resume_path, subject_type, subject_id, context, chain_id, chain_depth, resume_at) VALUES (gen_random_uuid(), '{WS}', 'ffffffff-0000-4000-8000-00000000019{N}', 1, gen_random_uuid(), now(), 's', '/p', 'issue', gen_random_uuid(), '{}'::jsonb, gen_random_uuid(), 0, now() + interval '1 day')`,
		cleanup: `DELETE FROM public.rule_delays WHERE rule_id = 'ffffffff-0000-4000-8000-00000000019{N}'; DELETE FROM public.rules WHERE id = 'ffffffff-0000-4000-8000-00000000019{N}'`,
	},
	"public.user_integration_accounts": {
		fks:     []string{"workspace_id,integration_id->integrations(workspace_id,id)"},
		parent:  `INSERT INTO public.integrations (id, workspace_id, type, name, auth_method) VALUES ('ffffffff-0000-4000-8000-00000000018{N}', '{WS}', 'github', 'probe', 'token')`,
		child:   `INSERT INTO public.user_integration_accounts (id, workspace_id, user_id, integration_id, external_user_id) VALUES (gen_random_uuid(), '{WS}', '00000000-0000-0000-0000-0000000000c9', 'ffffffff-0000-4000-8000-00000000018{N}', 'probe')`,
		cleanup: `DELETE FROM public.user_integration_accounts WHERE integration_id = 'ffffffff-0000-4000-8000-00000000018{N}'; DELETE FROM public.integrations WHERE id = 'ffffffff-0000-4000-8000-00000000018{N}'`,
	},
}

func init() {
	u108Probes["public.rules"] = seedProbe{
		fks:     []string{"owner_id->users(id)"},
		child:   `INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES ('ffffffff-0000-4000-8000-0000000001c{N}', '{WS}', 'probe', 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9')`,
		cleanup: `DELETE FROM public.rules WHERE id = 'ffffffff-0000-4000-8000-0000000001c{N}'`,
	}
	for k, v := range u108Probes {
		if v.parent != "" {
			v.parent = baseWorkspaces + v.parent
		} else {
			v.parent = baseWorkspaces
		}
		u108Probes[k] = v
	}
	for k, v := range u108Probes {
		seedProbes[k] = v
	}
}
