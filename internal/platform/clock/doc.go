// Package clock is the only time source of the platform; time.Now is forbidden elsewhere (F00 2.2, semgrep fails CI).
//
// Owner feature: F00 (docs/features/F00-platform-kit.md section 2.2). Implemented by U01.
// Contract: Clock.Now returns UTC. From(ctx) reads the request meta and falls back to System().
// Frozen by U00: signatures only. Files <= 150 lines.
package clock
