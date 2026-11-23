package main

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// Every prefix and every single-token deletion of a rich sample must be handled without a panic (truncated or malformed input).
const sample = `CREATE TABLE IF NOT EXISTS public."Kids" (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces (id),
  parent_id uuid REFERENCES parents, CONSTRAINT fk FOREIGN KEY (workspace_id, parent_id) REFERENCES parents (workspace_id, id), UNIQUE (workspace_id, id),
  LIKE other, CHECK (a > 1)) PARTITION BY RANGE (created_at);
ALTER TABLE ONLY kids ADD COLUMN IF NOT EXISTS workspace_id uuid, ADD CONSTRAINT x UNIQUE (workspace_id, id), ALTER COLUMN c SET DATA TYPE int;
ALTER TABLE kids ENABLE ROW LEVEL SECURITY; ALTER TABLE kids NO FORCE ROW LEVEL SECURITY;
CREATE POLICY p ON kids FOR ALL TO draqen_app USING (workspace_id = current_setting('x')::uuid);
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS i ON kids USING btree (workspace_id, id) WHERE id IS NOT NULL;
INSERT INTO partition_registry (t) VALUES ('kids'); WITH d AS (DELETE FROM kids RETURNING *) SELECT 1; SET LOCAL ROLE x; GRANT a TO b;`

func exercise(src string) {
	res, err := sqlscan.Scan(src)
	if err != nil {
		return
	}
	for i := range res.Stmts {
		res.Stmts[i].Section = "up"
	}
	f := migrate.File{Module: "m", Phase: migrate.Expand}
	checkStmts("x.sql", f, res, nil)
	ts := newTenants()
	for _, st := range res.Stmts {
		if info, ok := classify(st); ok {
			ts.feed("x.sql", st, info)
		}
	}
	ts.finish()
}

func TestNoPanicOnTruncatedAndMutatedInput(t *testing.T) {
	for i := 0; i <= len(sample); i++ {
		exercise(sample[:i])
	}
	res, err := sqlscan.Scan(sample)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range res.Stmts {
		for drop := range st.Toks {
			cut := append(append([]sqlscan.Token{}, st.Toks[:drop]...), st.Toks[drop+1:]...)
			s := st
			s.Toks = cut
			if info, ok := classify(s); ok {
				ts := newTenants()
				ts.feed("x.sql", s, info)
				ts.finish()
			}
		}
	}
}
