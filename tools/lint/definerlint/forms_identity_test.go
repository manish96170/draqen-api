package main

import "testing"

// F02-48: a deferred constraint trigger is a recognised trigger form and exactly the two reviewed extensions are accepted; any other extension is not.
func TestConstraintTriggerAndReviewedExtensions(t *testing.T) {
	for name, c := range map[string]struct{ sql, want string }{
		"constraint trigger":      {"CREATE CONSTRAINT TRIGGER trg_x AFTER INSERT ON public.t DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.f();\n", "ok"},
		"constraint without kind": {"CREATE CONSTRAINT x;\n", "error:not recognised"},
		"citext":                  {"CREATE EXTENSION IF NOT EXISTS citext;\n", "ok"},
		"pg_trgm":                 {"CREATE EXTENSION IF NOT EXISTS pg_trgm;\n", "ok"},
		"another extension":       {"CREATE EXTENSION IF NOT EXISTS dblink;\n", "error:not recognised"},
		"extension with a schema": {"CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA ops;\n", "error:not recognised"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := lint(repoPlus(t, map[string]string{extraFile: mhead + c.sql}))
			if c.want == "ok" {
				if err != nil || len(res.Findings) > 0 {
					t.Fatalf("want clean: %v %v", err, res.Findings)
				}
				return
			}
			if err == nil {
				t.Fatalf("want a tool error, got %s", res.summary())
			}
		})
	}
}
