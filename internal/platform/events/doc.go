// Package events is the one-transaction emit helper: Unit, outbox, history rows, change_log, relay and consumers (F00 2.2 platform/events).
//
// Owner feature: F00. Implemented by U12, U13, U40. Emission order in the tx: GUCs, authz, gates, business change, Unit.SyncID,
// history row, outbox, change_log (flush). Handlers must be idempotent (at-least-once). Inbox claims dedupe consumers.
// Frozen by U00: signatures only.
package events
