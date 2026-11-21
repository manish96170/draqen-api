## Work unit
Unit: <!-- e.g. F02-U07 -->  Feature doc: <!-- docs/features/F02-*.md -->  Refs: <!-- ticket -->

## What and why
<!-- 1-3 sentences. PR title is the squash commit: `type(scope): summary` -->

## Test evidence
<!-- commands run (make test, dq test <module>, dq lint), RULE-n -> test names, coverage of changed lines, skipped items with reasons -->

## Definition of done (testing-strategy.md section 23 + 18-parallel-build-plan rule 8)
- [ ] Unit tests incl. error/boundary paths; fake clock; every `RULE-n` of the unit has a named test
- [ ] Files within limits (`make lint-lines`); no new util/helpers dumping ground; reused platform/testkit instead of new copies
- [ ] Contract: `contract/<module>.yaml` updated (`x-permissions`, `x-visibility`, `x-entitlement`, examples); `make gen` clean; SDKs regenerated
- [ ] Authz matrix rows + permission atoms registered (addenda); entitlement key set
- [ ] Tenancy/visibility predicate on new queries; RLS on new tables (`workspace_id`, forced RLS)
- [ ] Events: payload schema test, outbox atomicity, consumer idempotency (if any)
- [ ] Migration: expand/contract lint, N-1 compat, resumable backfill (if any); migration-only commit
- [ ] Fixtures/seed/mocks updated; `testdata/` reviewed
- [ ] Performance: supporting index, EXPLAIN golden; k6 scenario if on a budget path
- [ ] Security: injection/IDOR cases; no new egress without SSRF guard
- [ ] Observability fields present (log assertion); i18n keys added
- [ ] Feature doc updated if behaviour changed; no skipped/loosened tests
- [ ] Breaking API change? label `api-break` and `contract/breaking-allow.yaml` entry
