# Paste log

Records when each fragment stops being a placeholder and becomes the only contract. Until a log file exists with a switch date for a fragment, section 4 of its owning feature doc is normative (`docs/12-api-conventions.md`, top note). The paste check (F28-U39) verifies the order below.

Order: foundation (`_base.yaml`, `common.yaml`), `developer-platform`, `webhooks-apikeys-oauth`, `issues`.

## Convention

- One file per fragment: `contract/PASTE-LOG/<fragment>.md`, where `<fragment>` is the fragment file name without `.yaml` (`foundation` covers `_base.yaml` and `common.yaml`).
- A file holds the one-row status table (owner doc, switch date, commit, paste check, drift check) and, below it, the adaptations made when the fragment was pasted.
- This README has no table: a lane adds or edits only its own fragment file, so lanes never conflict here. Add a new fragment by creating its file and, if the paste order changes, the Order line above.
- History is kept in the fragment files; do not rewrite another lane's file.

## Lane A decisions

### Multi-atom `x-permissions`, `[none]` and `[authenticated]` (owner decision, Dec 10 2026)

- List all atoms in `x-permissions`; add `x-permissions-mode: any|all` (default `all`, `any` where the feature doc says ANY of). The mode is valid only on operations with 2 or more atoms. The catalogue check validates every atom of the list.
- `[none]`: public operation, only with `x-auth: public` (or `security: []`). `[authenticated]`: any signed-in user may call it (no atom), only with `x-auth: bearer`. Both are the only entry of their list.
- The generator emits all atoms in `router.Route.Permissions` (sorted) and the effective mode in `gen.RouteMeta.PermissionsMode` (`""` below 2 atoms). The runtime does not read either yet: enforcement of `any|all` is the authorisation wiring's job and is a follow-up, so nothing changes at run time.
- Existing fragments keep the old "first atom plus a comment" form until their owner sweeps them (list in `tools/gen/routes/catalogue_firstatom_*_test.go`; `TestFirstAtomOnlyOperationsAreListed` still guards the comment form). Sweeping a fragment means listing all atoms, setting the mode and deleting its operations from the matching `firstAtomOnly` list.
- The four credential-less operations of `webhooks-apikeys-oauth.yaml` (`receiveIncomingWebhook`, `oauthAuthorize`, `oauthToken`, `oauthRevoke`) got `x-auth: public` so `[none]` is valid; they keep their `security`.


### Entitlement keys `sla.policies.max`, `sla.calendars.max`, `docs.collab` (owner decision, Dec 10 2026)

- They are registered in the docs catalogue addenda (`F15-permissions.md`: Pro 3, Plus 20, Enterprise unlimited policies; Pro 1, Plus and above unlimited calendars; `F12-permissions.md`: boolean `docs.collab`, Enterprise, other plans through the add-on `docs_collab`). `catalogs-snapshot/` is generated from the docs repo, so the keys reach this repo with the next `make catalog-sync` after that docs change merges. Nothing here edits the snapshot by hand.
- After the sync, `createSlaPolicy`, `createSlaCalendar` and `createCollabTicket` can name the keys in their fragments (their owners; see `PASTE-LOG/sla.md` and `PASTE-LOG/docs.md`).
