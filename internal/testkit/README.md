# internal/testkit

Test infrastructure lives in `internal/platform/testkit` (F00 2.2, section 11). This note is the usage guide (unit F00-U07).

## Database tests

```go
func TestMain(m *testing.M) { testkit.Main(m) } // removes the container at exit

func TestThing(t *testing.T) {
	d := testkit.NewDB(t) // clone of the migrated template, connected as draqen_app
	_ = d.Pool()          // *pgxpool.Pool; d.DSN() for db.Open
}
```

- One PostgreSQL 16 container per test process (docker required; the tests **skip** without it, or fail when `DRAQEN_TEST_REQUIRE_DOCKER=1`).
  Never an external database: there is no DSN override, by design.
- The template database is built once with the real migration runner (`db/migrations`, as `draqen_migrate`), then each `NewDB` is
  `CREATE DATABASE ... TEMPLATE` (about 0.2 s). The clone is dropped at test end.
- The pool only ever connects as `draqen_app`. Every new connection is checked (not superuser, no BYPASSRLS/CREATEROLE/CREATEDB/REPLICATION, owns
  nothing, member of no role at all, transitively) and refused otherwise; every release runs `DISCARD ALL` so role and GUCs never leak between tests.
- `NewDB` fails when any table with a `workspace_id` column lacks ENABLE and FORCE ROW LEVEL SECURITY. Fixture tables go through
  `testkit.NewDBWith(t, testkit.Options{OwnerSQL: ...})` or `d.OwnerExec(t, sql)` (run as the owner; the RLS check and the test grant matrix run after every call, and again at cleanup).
- Cleanup: `Main` removes the container; on Unix a detached watcher removes it if the process is killed, and the next run reaps containers of dead owners on the same host (never a live owner's). Windows has no watcher or liveness check, so a killed run there leaves the container until you remove it (`docker rm -fv` on label `draqen-testkit=1`).

UNAPPROVED: the roles and the `draqen_app` grants of the template are created by test-only SQL (`testdb_cluster.go`, `testdb_template.go`)
because no merged migration creates the DEC-1 roles yet (U58, F27-I02). Replace it when they land.

## HTTP tests

`testkit.NewServer(t, ServerOptions{Routes, Handlers})` serves the real chain (auth, tenancy, guard, problem writer) with the fake
Authenticator, WorkspaceResolver and MemberLookup. Build actors with `s.Member(t, ws, "internal"|"customer"|"guest")`, `s.APIKey`,
`s.InstanceAdmin`, `s.System`; call `s.Do(t, actor, method, path, body)`, which asserts the problem schema on every status >= 400.

## Seed hooks

`testkit.NewSeedRegistry()`; modules `Register(SeedHook{Name, Run})`; `Run(ctx, q, profile, seed)` runs hooks in name order, each with its
own random stream, id generator and fake clock (`SeedEnv`), so output depends only on `(profile, seed)`.
