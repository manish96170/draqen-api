// Package collab implements collaborative editing.
//
// Owner feature: F12 (docs/features/F12-*.md). Contract: contract/docs.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package collab
