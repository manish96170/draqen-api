// Package workflow implements workflow and gates.
//
// Owner feature: F06 (docs/features/F06-*.md). Contract: contract/workflow.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package workflow
