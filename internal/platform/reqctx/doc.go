// Package reqctx carries the Actor and request Meta through context.Context (F00 2.2 platform/reqctx).
//
// Owner feature: F00. Implemented by U02. Context keys are private; use the accessors only.
// Workers and system actors are always member type "internal" (D-F00-7). MetaFrom never returns nil.
// Frozen by U00: signatures only.
package reqctx
