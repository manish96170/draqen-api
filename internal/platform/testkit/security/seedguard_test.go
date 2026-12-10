//go:build dbtest

package security

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const anyAppPrivSQL = `SELECT
 coalesce((SELECT string_agg(p, ',') FROM unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER']) p WHERE has_table_privilege('draqen_app', $1::regclass, p)), '')
 || coalesce((SELECT string_agg(a.attname || ':' || p, ',') FROM pg_attribute a, unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'REFERENCES']) p
    WHERE a.attrelid = $1::regclass AND a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege('draqen_app', $1::regclass, a.attnum, p)), '')`

// noAppPrivilege: the app role (and so PUBLIC) holds no privilege of any kind on the relation: not one of the seven table privileges and no column privilege.
func noAppPrivilege(name string) func(context.Context, env, []table) error {
	return func(ctx context.Context, e env, tabs []table) error {
		t, err := find(tabs, name)
		if err != nil {
			return err
		}
		var got *string
		if err := e.pool.QueryRow(ctx, anyAppPrivSQL, t.q()).Scan(&got); err != nil {
			return fmt.Errorf("privilege query failed (%s)", state(err))
		}
		if got != nil && *got != "" {
			return fmt.Errorf("%s: the app role gained privileges: %s", name, *got)
		}
		return nil
	}
}

const fkSigSQL = `SELECT c.conname, (SELECT string_agg(a.attname, ',' ORDER BY k.o) FROM unnest(c.conkey) WITH ORDINALITY k(n, o) JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.n)
 || '->' || c.confrelid::regclass::text || '(' || (SELECT string_agg(a.attname, ',' ORDER BY k.o) FROM unnest(c.confkey) WITH ORDINALITY k(n, o) JOIN pg_attribute a ON a.attrelid = c.confrelid AND a.attnum = k.n) || ')'
 FROM pg_constraint c WHERE c.conrelid = $1::regclass AND c.contype = 'f'`

// seedProbe: what makes a one-statement seed plan reviewable. fks are the foreign keys that make a generated INSERT impossible (exact columns and target, so
// dropping one while an unrelated one remains is caught). For a child table, parent creates the parent row in the foreign workspace as the owner, child is the
// app role's insert of ONLY the child row there (the parent exists, so a refusal can only come from the child's policy) and cleanup removes both.
type seedProbe struct {
	fks                    []string
	parent, child, cleanup string
}

const (
	glossaryProbeID = "ffffffff-0000-4000-8000-0000000001a{N}"
	secretProbeID   = "ffffffff-0000-4000-8000-0000000001b{N}"
	versionProbeID  = "ffffffff-0000-4000-8000-0000000001c{N}"
)

var seedProbes = map[string]seedProbe{
	"public.glossary_entries": {
		fks:     []string{"workspace_id,glossary_id->glossaries(workspace_id,id)"},
		parent:  `INSERT INTO public.teams (id, workspace_id, key, name, sort_key) VALUES ('` + glossaryProbeID + `', '{WS}', 'G' || upper(substr(md5(random()::text), 1, 6)), 'probe', 'a'); INSERT INTO public.glossaries (id, workspace_id, name, scope, team_id) VALUES ('` + glossaryProbeID + `', '{WS}', 'probe', 'team', '` + glossaryProbeID + `')`,
		child:   `INSERT INTO public.glossary_entries (id, workspace_id, glossary_id, source_lang, term, term_normalized) VALUES (gen_random_uuid(), '{WS}', '` + glossaryProbeID + `', 'en', 'probe', 'probe')`,
		cleanup: `DELETE FROM public.glossary_entries WHERE glossary_id = '` + glossaryProbeID + `'; DELETE FROM public.glossaries WHERE id = '` + glossaryProbeID + `'; DELETE FROM public.teams WHERE id = '` + glossaryProbeID + `'`,
	},
	"public.managed_secret_versions": {
		fks: []string{"workspace_id,secret_id->managed_secrets(workspace_id,id)"},
		parent: `WITH s AS (INSERT INTO public.managed_secrets (id, workspace_id, owner_domain, owner_ref, purpose, current_version_id) VALUES ('` + secretProbeID + `', '{WS}', 'probe', 'probe', 'generic', '` + versionProbeID + `') RETURNING id)
 INSERT INTO public.managed_secret_versions (id, workspace_id, secret_id, version_no, status) SELECT '` + versionProbeID + `', '{WS}', id, 1, 'active' FROM s`,
		child:   `INSERT INTO public.managed_secret_versions (id, workspace_id, secret_id, version_no, status) VALUES (gen_random_uuid(), '{WS}', '` + secretProbeID + `', 2, 'next')`,
		cleanup: `DELETE FROM public.managed_secrets WHERE id = '` + secretProbeID + `'`,
	},
	"public.managed_secrets": {
		fks: []string{"workspace_id,id,current_version_id->managed_secret_versions(workspace_id,secret_id,id)", "workspace_id,id,next_version_id->managed_secret_versions(workspace_id,secret_id,id)"},
		// the deferred pointer is not checked inside the never-committed probe transaction, so only the policy can refuse the row
		child:   `INSERT INTO public.managed_secrets (id, workspace_id, owner_domain, owner_ref, purpose, current_version_id) VALUES (gen_random_uuid(), '{WS}', 'probe', 'probe', 'generic', gen_random_uuid())`,
		cleanup: `DELETE FROM public.managed_secrets WHERE owner_domain = 'probe' AND workspace_id = '{WS}'`,
	},
}

type probeWorkspace struct{ ws, n string }

func (w probeWorkspace) expand(sql string) string {
	return strings.NewReplacer("{WS}", w.ws, "{N}", w.n).Replace(sql)
}

func fkSignatures(ctx context.Context, e env, rel string) (map[string]bool, error) {
	rows, err := e.pool.Query(ctx, fkSigSQL, rel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n, sig string
		if err := rows.Scan(&n, &sig); err != nil {
			return nil, err
		}
		out[strings.ReplaceAll(sig, "public.", "")] = true
	}
	return out, rows.Err()
}

// appWritableSeedCheck: the reason of a one-statement seed still holds (the app role writes the table and every named foreign key still exists), and the
// child row alone, aimed at a workspace that is not the context, is refused by RLS.
func appWritableSeedCheck(name string) func(context.Context, env, []table) error {
	return func(ctx context.Context, e env, tabs []table) error {
		t, err := find(tabs, name)
		if err != nil {
			return err
		}
		pr := seedProbes[name]
		have, err := fkSignatures(ctx, e, t.q())
		if err != nil {
			return fmt.Errorf("foreign key query failed (%s)", state(err))
		}
		for _, want := range pr.fks {
			if !have[want] {
				return fmt.Errorf("%s: the foreign key %s is gone: the seed statement is no longer needed, or the table lost an isolation constraint", name, want)
			}
		}
		if !t.Ins {
			return fmt.Errorf("%s: the app role cannot INSERT any more: remove the seed plan entry", name)
		}
		own, foreign := probeWorkspace{wsA, "2"}, probeWorkspace{wsB, "1"}
		for _, w := range []probeWorkspace{own, foreign} {
			if pr.parent != "" {
				if err := ownerAs(e, w.ws, w.expand(pr.parent)); err != nil {
					return fmt.Errorf("%s: the probe parent could not be created (%s)", name, state(err))
				}
			}
			defer func(w probeWorkspace) { _ = ownerAs(e, w.ws, w.expand(pr.cleanup)) }(w)
		}
		// positive control: the identical child insert into the own workspace must succeed as the app role, so a refusal below is not a missing privilege
		if err := inTx(e.pool, wsA, false, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, own.expand(pr.child))
			return err
		}); err != nil {
			if state(err) == "42501" {
				return fmt.Errorf("%s: cannot distinguish RLS from privilege: the child INSERT into the own workspace is refused with 42501 (%v)", name, err)
			}
			return fmt.Errorf("%s: the child INSERT into the own workspace failed (%s): %v", name, state(err), err)
		}
		err = inTx(e.pool, wsA, false, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, foreign.expand(pr.child))
			return err
		})
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" || !strings.Contains(pe.Message, "row-level security policy") {
			return fmt.Errorf("%s: the child row alone, for another workspace than the context, was not refused by the RLS policy (%v)", name, err)
		}
		return nil
	}
}
