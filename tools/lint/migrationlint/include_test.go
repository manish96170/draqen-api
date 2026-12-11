package main

import "testing"

const inclTbl = "CREATE TABLE a (id uuid, org_id uuid, s int, t int, created_at timestamptz);\n"

func TestIndexIncludeAllowed(t *testing.T) {
	cases := []struct{ name, sql string }{
		{"include", "CREATE INDEX i ON a (org_id, s) INCLUDE (t);"},
		{"include lower case", "create index i on a (org_id) include (s, t);"},
		{"unique include", "CREATE UNIQUE INDEX i ON a (org_id, id) INCLUDE (s);"},
		{"include with where", "CREATE INDEX i ON a (org_id) INCLUDE (s) WHERE t > 0;"},
		{"include after expression key", "CREATE INDEX i ON a (org_id, lower(s::text)) INCLUDE (t);"},
		{"include quoted identifiers", `CREATE INDEX i ON a ("org_id") INCLUDE ("s", "t");`},
		{"include multi line", "CREATE INDEX i\n  ON a (org_id,\n    s)\n  INCLUDE (\n    t,\n    created_at\n  )\n  WHERE s IS NOT NULL;"},
		{"include no space before paren", "CREATE INDEX i ON a (org_id)INCLUDE(t);"},
		{"no include", "CREATE INDEX i ON a (org_id, s);"},
	}
	for _, c := range cases {
		if got := rules(one(t, fExpand, inclTbl+c.sql)); got != "" {
			t.Errorf("%s: unexpected findings %q", c.name, got)
		}
	}
}

func TestIndexIncludeStillChecked(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"unknown call in key still flagged", "CREATE INDEX i ON a (org_id, evil(s)) INCLUDE (t);", "unknown-call"},
		{"unknown call in where still flagged", "CREATE INDEX i ON a (org_id) INCLUDE (s) WHERE evil(t);", "unknown-call"},
		{"include as a function call in dml", "UPDATE a SET s = include(1) WHERE t = 1;", "unknown-call"},
		{"include call after an operand", "SELECT 1 + include (2);", "unknown-call"},
	}
	for _, c := range cases {
		if got := rules(one(t, fExpand, inclTbl+c.sql)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestIncludeColumnsAreNotKeyColumns(t *testing.T) {
	strip := func(u string) string {
		return goodParentNoUnique() + u
	}
	cases := []struct{ name, sql, want string }{
		{"key pair with include", "CREATE UNIQUE INDEX u ON parents (workspace_id, id) INCLUDE (extra);", ""},
		{"include completes nothing", "CREATE UNIQUE INDEX u ON parents (workspace_id) INCLUDE (id);", "tenant-unique"},
		{"include on a third key column is not a key pair", "CREATE UNIQUE INDEX u ON parents (id) INCLUDE (workspace_id);", "tenant-unique"},
		{"include with where is partial", "CREATE UNIQUE INDEX u ON parents (workspace_id, id) INCLUDE (extra) WHERE id IS NOT NULL;", "tenant-unique"},
		{"multi line include", "CREATE UNIQUE INDEX u\n ON parents (workspace_id, id)\n INCLUDE (\n extra\n );", ""},
	}
	for _, c := range cases {
		if got := tenant(t, strip(c.sql)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func goodParentNoUnique() string {
	return "CREATE TABLE parents (\n  id uuid PRIMARY KEY,\n  extra int,\n  workspace_id uuid NOT NULL REFERENCES workspaces (id)\n);\n" +
		"ALTER TABLE parents ENABLE ROW LEVEL SECURITY;\nALTER TABLE parents FORCE ROW LEVEL SECURITY;\n" +
		"CREATE POLICY tenant ON parents USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);\n"
}
