// Package syncer implements external sync.
//
// Owner feature: F21 (docs/features/F21-*.md). Contract: contract/f21-data.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package syncer
