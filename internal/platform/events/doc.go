// Package events is the one-transaction emit helper: Unit, outbox, history rows, change_log, relay and consumers (F00 2.2 platform/events).
//
// Owner feature: F00. Implemented by U12, U13, U40. Lock order of 02 3.1 (DEC-2): GUCs, authz, gates, business change, audit.write
// (Emit stages and writes audit immediately), then Unit.Seal = NextSyncID LAST, then history, outbox, change_log inserts.
// Emit never allocates; Emit and AuditOnly after Seal return ErrSealed. Handlers must be idempotent (at-least-once). Inbox claims dedupe consumers.
// Frozen by U00: signatures only.
package events
