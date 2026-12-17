package main

import "testing"

func TestGuardedGrantIsTheOnlyDoBlock(t *testing.T) {
	const ok = "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_instance') THEN GRANT SELECT ON instance_health_state TO draqen_instance; END IF; END $g$;"
	cases := []struct{ name, sql, want string }{
		{"the guarded grant", ok, ""},
		{"another role in the grant", "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_instance') THEN GRANT SELECT ON instance_health_state TO draqen_app; END IF; END $g$;", "unclassified"},
		{"another matching role", "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_app') THEN GRANT SELECT ON instance_health_state TO draqen_app; END IF; END $g$;", "unclassified"},
		{"another matching table", "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_instance') THEN GRANT SELECT ON other_table TO draqen_instance; END IF; END $g$;", "unclassified"},
		{"another role and table", "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_app') THEN GRANT SELECT ON some_table TO draqen_app; END IF; END $g$;", "unclassified"},
		{"insert instead of select", "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_instance') THEN GRANT INSERT ON instance_health_state TO draqen_instance; END IF; END $g$;", "unclassified"},
		{"extra statement", "DO $g$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_instance') THEN GRANT SELECT ON instance_health_state TO draqen_instance; DROP TABLE jobs; END IF; END $g$;", "unclassified"},
		{"dynamic sql", "DO $g$ BEGIN EXECUTE 'DROP TABLE jobs'; END $g$;", "unclassified"},
		{"language clause", "DO LANGUAGE plpgsql $g$ BEGIN NULL; END $g$;", "unclassified"},
	}
	for _, c := range cases {
		if got := rules(one(t, fExpand, c.sql)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
