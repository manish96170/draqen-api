// Package usage is the buffered usage meter (F00 2.2 platform/usage).
//
// Owner feature: F00. Implemented by U18. Add never blocks the request; flush every 5 s or 200 increments as one multi-row upsert,
// at the end of every Lambda invocation and on shutdown. Frozen by U00: signatures only.
//
// Postgres adapters (U88): PgSink (pg_sink.go) implements Sink over usage_counters with per-workspace transactions and a Batch receipt
// in idempotency_keys; Row.Batch and the exact resend of a failed attempt are additive to U18.
package usage
