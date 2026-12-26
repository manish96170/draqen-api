// Package sortkey implements fractional sort keys.
//
// Owner feature: F08 (docs/features/F08-*.md). Contract: contract/issue-views.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
//
// Production reorder and rebalance code MUST use TryBetween and TryBetweenN and handle ErrTooLong by rebalancing
// (F08 8.2 Batch 1). Between and BetweenN panic on invalid input or overflow and are for tests and known-valid inputs.
package sortkey
