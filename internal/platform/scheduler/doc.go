// Package scheduler registers and runs named ticks (F00 2.2 platform/scheduler, events.md section 6).
//
// Owner feature: F00. Implemented by U16. Container mode: in-process ticker with advisory-lock leader election per tick name;
// Lambda mode: Handle receives the EventBridge Scheduler payload. Ticks must be idempotent. Frozen by U00: signatures only.
package scheduler
