# tools/gen/routes

Generates `internal/gen/routes_gen.go` from `contract/*.yaml` (`dq gen`). Operation extensions must be canonical (`knownExt` in `normalise.go`); an unknown `x-*` fails.

## x-permissions

- A list of the atoms the operation can need, all of them. Every atom must exist in the catalogue snapshot (`catalogue_check.go`) or match a dynamic family (`field.<key>.edit`).
- `x-permissions-mode: any|all` (default `all`): `all` means every atom is required, `any` means one suffices. Valid only with 2 or more atoms; any other use or value is an error. The effective mode is emitted as `PermissionsMode` in `gen.RouteMeta` (empty below 2 atoms). The runtime does not read `Permissions` or the mode yet.
- `[none]`: public operation, requires `x-auth: public` (or `security: []`).
- `[authenticated]`: any signed-in user may call it, no atom; requires `x-auth: bearer`.
- `none` and `authenticated` are never mixed with other atoms.
- Operations of `bearer` and `instance` auth need a non-empty list; `signed` operations use `[]`.

Fragments not yet swept still keep only the first atom plus a `# also` comment: see the `catalogue_firstatom_*_test.go` lists.
