// Package outbox holds the thin aliases of F00 2.3 for the spellings sibling feature docs used (outbox.Emit, Append, Write, EmitAll).
//
// Owner feature: F00 (U12). Every function delegates to events.From(tx), the Unit of the transaction; new code uses events.Unit directly.
// The spellings with no entity or idempotency key (Write(tx, "type", payload)) are refused: the catalogue needs both (RULE-10).
package outbox
