# draqen-api
Backend. See `../docs/` for product docs and ADRs. Local notes in `docs/`.
Status: docs only, no code yet.

Status: planning/prototype, private repository, not yet published.

## Go module path (deviation)

The module path is `github.com/manish96170/draqen-api` (personal, generic product), not `github.com/draqen/draqen-api` as written in `docs/repo-layout.md`. The Go directive is `go 1.26.11` (a security patch floor: govulncheck reports standard-library vulnerabilities fixed up to go1.26.11; the minor 1.26 was forced by the OpenTelemetry dependency (`go.opentelemetry.io/otel/attribute`)).

## Platform interfaces (F00-U00)

`internal/platform/*` holds the frozen interfaces (`doc.go`, `iface.go`, `stubs.go` with panicking stubs named after the unit that replaces them). `internal/platform/testkit/fakes*.go` has in-memory fakes with compile-time `var _ Iface = (*Fake)(nil)` assertions. After U00 merges, signature changes are additive only (PR to F00 owners).

## Licence

Proprietary, all rights reserved. A separate paid licence agreement is required to use, run, deploy, host, copy, modify or distribute this software. Reading the source for evaluation is allowed under the terms in [LICENSE](LICENSE) (DRAFT, pending legal review). Third-party components: see [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
