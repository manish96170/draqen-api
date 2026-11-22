// Package flags evaluates operational feature flags (F00 2.2 platform/flags, 06 17.1: flags are not entitlements).
//
// Owner feature: F00. Implemented by U18. Rollout is a stable hash(key, workspace or user) < rollout_percent. Cache 30 s.
// Frozen by U00: signatures only.
package flags
