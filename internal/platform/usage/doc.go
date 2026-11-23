// Package usage is the buffered usage meter (F00 2.2 platform/usage).
//
// Owner feature: F00. Implemented by U18. Add never blocks the request; flush every 5 s or 200 increments as one multi-row upsert,
// at the end of every Lambda invocation and on shutdown. Frozen by U00: signatures only.
package usage
