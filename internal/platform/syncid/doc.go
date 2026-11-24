// Package syncid allocates workspace sync ids (F00 2.2 "platform/pgtx": the package name is syncid; "sync" is forbidden, it collides with stdlib).
//
// Owner feature: F00. Implemented by U12 (NextSyncID) and U62 (order.go statement classes, lock-order lint tools/lint/lockorderlint, DEC-2; the workspace comes from the GUC, there is no ws parameter).
// Rules: allocate LAST in the write transaction (after authz, gates, business change and audit.write), never earlier;
// bulk paths allocate one id per chunk; no advisory lock; no network call between allocation and commit.
// Frozen by U00: signatures only.
package syncid
