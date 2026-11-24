// Package roles holds the dbtest suite of F00-U58: the DEC-1 roles, grants, policies and definer inventory of
// db/migrations/platform/20260101000500_roles_and_grants.sql and deploy/sql/draqen_roles.sql, proved on a real PostgreSQL 16 through the
// catalogue (pg_roles, pg_auth_members, has_*_privilege, pg_policies, pg_proc) and by refusal tests as the real roles.
// Run with `go test -tags dbtest ./tests/roles`. Owner: F00.
package roles
