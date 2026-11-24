# catalogs-snapshot

Vendored copy of `docs/catalogs` of the private docs repository: the merged YAML catalogues (`events.merged.yaml`, `permissions.merged.yaml`), their Markdown sources, `addenda/` and `tools/merge.py`. The generators read it (`make gen-platform CATALOGS=catalogs-snapshot`, the default) and `catverify` re-runs `merge.py` against it, so the whole directory is needed. `MANIFEST.json` records the docs commit and the SHA-256 of every file.

Do not edit these files by hand.

## Update procedure

1. In the docs checkout, commit the catalogue change (the snapshot refuses uncommitted changes under `docs/catalogs`).
2. Here: `make catalog-sync DOCS=<docs checkout>`, then `make gen-platform check-gen lint-platform test`.
3. Commit `catalogs-snapshot/` in a reviewed PR. The diff shows exactly which catalogue entries changed.

## Freshness

CI runs `make catalog-check`: it fails only when `MANIFEST.json` and the files disagree (hand edit, partial copy). It does not contact the docs repo, so CI stays green when docs moves ahead. Staleness is visible by comparing `docs_commit` with the docs head; the owner of a docs catalogue change opens the sync PR here (owner decision pending: whether a docs-side job should open it automatically).
