// Package devtool implements the developer commands behind cmd/dq (F00 8.13, unit U26): dev, up, gen, lint, seed, explain-authz and the
// migrate hand-over. It uses the standard library only; everything that touches the machine goes through Env (Runner, Getenv, HTTP client,
// clock), so the commands are tested with fakes and need no Docker. Nothing here imports a database driver: migrate, seed and explain-authz
// are injected by cmd/dq.
package devtool
