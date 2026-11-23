// Package queue is the message queue port with Postgres and SQS adapters (F00 2.2 platform/queue, ADR-014 ports and adapters).
//
// Owner feature: F00. Implemented by U14 (Postgres) and U15 (SQS). Handler contract: nil = ack, error = nack with backoff,
// Permanent(err) = ack and DLQ record. Payload <= 64 KB, larger goes to an S3 pointer. Frozen by U00: signatures only.
package queue
