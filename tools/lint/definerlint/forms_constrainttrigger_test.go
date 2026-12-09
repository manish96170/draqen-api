package main

import (
	"strings"
	"testing"
)

// F02-48: a deferred CREATE CONSTRAINT TRIGGER is a trigger like CREATE TRIGGER (it runs the function with the privileges of the writer, never the owner's);
// the other CREATE CONSTRAINT forms stay unrecognised.
func TestConstraintTriggerForm(t *testing.T) {
	const fn = "CREATE FUNCTION public.ct_fn() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$ BEGIN RETURN NULL; END $f$;\nCREATE TABLE public.ct_t (a int);\n"
	cases := map[string]struct {
		sql string
		err bool
	}{
		"constraint trigger": {fn + "CREATE CONSTRAINT TRIGGER ct AFTER UPDATE ON public.ct_t DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.ct_fn();\n", false},
		"constraint other":   {fn + "CREATE CONSTRAINT ct ON public.ct_t;\n", true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := lint(repoPlus(t, map[string]string{extraFile: mhead + c.sql}))
			if c.err != (err != nil && strings.Contains(err.Error(), "not recognised")) {
				t.Fatalf("want error %v, got %v", c.err, err)
			}
		})
	}
}
