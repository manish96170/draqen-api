package main

import (
	"strings"
	"testing"
)

const child = "public.audit_payloads_default"

// Round 4 of the review of PR 54: each case fails on b189344. "error:text" is a tool error, "no:rule" means that rule must not be reported.
func TestReviewRound4(t *testing.T) {
	cfg := "CREATE TABLE public.rev_config (v text);\nINSERT INTO public.rev_config VALUES (pg_catalog.set_config('search_path', 'ops, public', false));\n"
	g := "GRANT EXECUTE ON FUNCTION claim_consumer_inbox(text, uuid) TO "
	cases := map[string]struct{ sql, want string }{
		"R4-01 set_config then unqualified grant":   {cfg + g + "draqen_worker;\n", "error:set_config"},
		"R4-01 set_config then PUBLIC grant":        {cfg + g + "PUBLIC;\n", "error:set_config"},
		"R4-01 set_config in a body outside app.*":  {"CREATE FUNCTION public.sp() RETURNS void LANGUAGE plpgsql AS $$ BEGIN PERFORM set_config('search_path', 'ops', false); END $$;\n", "dynamic-ddl"},
		"R4-01 SET search_path in a body":           {"CREATE FUNCTION public.sp() RETURNS void LANGUAGE plpgsql AS $$ BEGIN SET search_path = ops; END $$;\n", "dynamic-ddl"},
		"R4-02 DROP POLICY IF EXISTS of an absent":  {"DROP POLICY IF EXISTS rev_missing ON " + child + ";\nCREATE POLICY rev_open ON " + child + " FOR SELECT TO draqen_app USING (true);\n", "partition-policy"},
		"R4-02 same with comments and quoted names": {"DROP/**/POLICY IF EXISTS \"rev_missing\" ON \"public\".\"audit_payloads_default\";\nCREATE POLICY \"rev_open\" ON \"public\".\"audit_payloads_default\" FOR SELECT TO draqen_app USING (true);\n", "partition-policy"},
		"R4-02 policy created and dropped":          {"CREATE POLICY rev_open ON " + child + " FOR SELECT TO draqen_app USING (true);\nDROP POLICY rev_open ON " + child + ";\n", "no:partition-policy"},
		"R4-03 function grant with grant option":    {"GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app WITH GRANT OPTION;\n", "error:not recognised"},
		"R4-03 table grant with grant option":       {"GRANT SELECT ON TABLE " + child + " TO draqen_app WITH GRANT OPTION;\n", "error:not recognised"},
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
			case strings.HasPrefix(c.want, "no:"):
				if ruleSet(res.Findings)[strings.TrimPrefix(c.want, "no:")] {
					t.Fatalf("unexpected %s: %v", c.want, res.Findings)
				}
			case !ruleSet(res.Findings)[c.want]:
				t.Fatalf("want rule %s, got %q", c.want, rules(res.Findings))
			}
		})
	}
}
