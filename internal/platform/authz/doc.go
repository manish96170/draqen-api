// Package authz is the authorization engine: Can, Require, Plan, Explain (F00 2.2 platform/authz, ADR-008, data-model/01 4.2).
//
// Owner feature: F00 implements resolution (D-F00-4); feature 01 owns data, CRUD and the SnapshotLoader.
// Contract: resolution follows 01 4.2 steps 1-12; cache keyed (ws, authz_version), TTL hard cap 60 s, version read per request;
// every denied check of an atom with audit level security writes audit_log via events.Unit.AuditOnly.
// Implemented by U10. Frozen by U00: signatures only.
package authz
