// Package entitlements is the F25 entitlement resolver: precedence override > licence > add-on > plan > registry default (F25 RULE-1, 8.2),
// aliases (RULE-2), fail closed, required_plan for upgrade prompts (RULE-3) and the denial shape (EntitlementError, 4.1).
//
// Owner feature: F25 (unit U03). Public interface: ports.go. It reads the layers of a workspace through the platform Source
// (internal/platform/entitlements, the Postgres loader of F00-U88) and the plan matrix through MatrixSource; it holds no SQL and no number
// of its own: a limit is what the layers say, null is unlimited, and a missing or malformed value is the fail-closed limit 0.
//
// File names: the module name rule of tools/lint/smallfiles allows only handler_, service_, repo_, module, ports, types, errors and doc,
// so the files of the F25 layout (resolver, resolve_value, aliases, required_plan) carry the prefix service_.
package entitlements
