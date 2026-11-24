// Package usage is the buffered usage meter (F00 2.2 platform/usage).
//
// Owner feature: F00. Implemented by U18. Add never blocks the request; flush every 5 s or 200 increments as one multi-row upsert,
// at the end of every Lambda invocation and on shutdown. Frozen by U00: signatures only.
//
// Postgres adapters (U88): PgSink (pg_sink.go) implements Sink over usage_counters with per-workspace transactions and a Batch receipt
// in idempotency_keys (retained ReceiptRetentionDays, so an ambiguous batch replays within that horizon); with WithThresholds the counters,
// the receipt, the usage_events row and the staged usage.limit_* event (events.Unit) commit in ONE transaction, so a crash leaves all or none
// and a replay repeats nothing. The meter buffer itself is in memory: a process death loses the unflushed increments (the exact path,
// AddInTx and AddRulesInTx, is the crash-durable one). A failed flush keeps its rows and every later increment in order and retries them
// first under the same Batch; a read after an ambiguous commit asks the Sink (Applied) whether the batch is already stored.
// Row.Batch and the exact resend of a failed attempt are additive to U18 (unapproved, see the PR).
package usage
