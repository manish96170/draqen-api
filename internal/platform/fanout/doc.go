// Package fanout runs tenant work once per placement (F00 section 16.2 and 16.3; multi-company-deployment.md sections 8 and 10.4).
//
// Owner feature: F00. Signatures frozen by U72; the runtime (parallel workers, per-placement timeout, breaker, idle skip) is U49.
// Rule (F00 16.3, multi-company-deployment.md 10.4): every relay, tick, sweep and worker loop that touches tenant tables runs per placement
// with bounded parallelism (default 8) and a per-placement timeout and breaker; one slow placement never delays the others.
// ADR-013 consequence: background work fans out per placement because the outbox, jobs and counters live in the company's database.
// ADR-014: this package depends only on tenancy and the standard library (no provider types); the list source is tenancy.Resolver.
// A change to a signature needs a PR to the F00 owners.
package fanout
