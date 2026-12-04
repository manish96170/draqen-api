package main

import (
	"strings"
	"testing"
)

const e3 = "CREATE FUNCTION public.rev_build() RETURNS void LANGUAGE plpgsql AS E'BEGIN EXE\\103UTE format(''CREATE %s ops.sneaky() RETURNS int LANGUAGE sql SECURITY DEFINER AS %L'', ''FUNCTION'', ''SELECT 1''); END';\nSELECT public.rev_build();\n"

// Round 3 of the review of PR 54: each case fails on fcb9187. "error:text" is a tool error (exit 2), anything else a finding rule.
func TestReviewRound3(t *testing.T) {
	cases := map[string]struct{ sql, want string }{
		"R3-01 comment between keywords in a DO block": {"DO $body$ BEGIN CREATE/**/FUNCTION ops.sneaky() RETURNS int LANGUAGE sql SECURITY DEFINER AS $fn$ SELECT 1 $fn$; END $body$;\n", "error:not recognised"},
		"R3-01 escaped EXECUTE in a string body":       {e3, "error:dollar-quoted"},
		"R3-02 foreign partition":                      {ptab + "CREATE FOREIGN TABLE ops.rev_x PARTITION OF ops.rev_parent DEFAULT SERVER rev_server;\n", "error:not recognised"},
		"R3-03 quoted grantee":                         {"GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO \"DRAQEN_APP\";\n", "grantee"},
		"R3-03 quoted owner":                           {"ALTER FUNCTION ops.read_outbox_envelope(uuid, timestamptz) OWNER TO \"DRAQEN_DEFINER\";\n", "owner"},
		"R3-04 invalid SQL":                            {"SELECT FROM;\n", "error:not recognised"},
		"R3-04 DO block":                               {"DO $$ BEGIN NULL; END $$;\n", "error:not recognised"},
		"R3-04 role membership":                        {"GRANT draqen_definer TO draqen_app;\n", "error:not recognised"},
		"R3-04 drop schema":                            {"DROP SCHEMA ops CASCADE;\n", "error:not recognised"},
		"R3-04 table without action":                   {"ALTER TABLE ops.rev_parent;\n", "error:not recognised"},
		"R3-04 CREATE inside a body":                   {"CREATE FUNCTION public.mk() RETURNS void LANGUAGE plpgsql AS $$ BEGIN CREATE TABLE public.zz (a int); END $$;\n", "dynamic-ddl"},
		"R3-04 DEFINER in another statement":           {"CREATE VIEW public.v3 AS SELECT 1 AS definer;\n", "error:DEFINER"},
		"R3-04 default privileges":                     {"ALTER DEFAULT PRIVILEGES IN SCHEMA auth GRANT EXECUTE ON FUNCTIONS TO draqen_app;\n", "error:DEFAULT PRIVILEGES"},
		"R3-04 listed call stays":                      {"SELECT ops.check_roles();\n", "ok"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := lint(repoPlus(t, map[string]string{extraFile: mhead + c.sql}))
			switch msg, isErr := strings.CutPrefix(c.want, "error:"); {
			case isErr:
				if err == nil || !strings.Contains(err.Error(), msg) {
					t.Fatalf("want a tool error containing %q, got %v (%s)", msg, err, res.summary())
				}
			case err != nil:
				t.Fatal(err)
			case c.want == "ok":
				if len(res.Findings) > 0 {
					t.Fatalf("want clean: %v", res.Findings)
				}
			case !ruleSet(res.Findings)[c.want]:
				t.Fatalf("want rule %s, got %q", c.want, rules(res.Findings))
			}
		})
	}
}
