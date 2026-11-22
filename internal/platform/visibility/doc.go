// Package visibility composes the read predicate of an entity from fixed layers L1, L1b, L1c, L2, L3 (F00 2.2, data-model/01 4.4).
//
// Owner feature: F00 (providers L1b and the customer filter are supplied by modules security and 05).
// Contract: WHERE alias.workspace_id=$ws AND alias.deleted_at IS NULL AND L1 AND L1b AND L1c AND L2 AND L3; each layer returns
// the empty string when trivially true; single-resource GET answers 404 when absent; counts, search and exports use the same Composed.
// The typed VisibleIssues backstop (ADR-008 addendum, D-09) lives in feature 04, not here.
// Implemented by U11. Frozen by U00: signatures only.
package visibility
