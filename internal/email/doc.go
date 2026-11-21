// Package email implements inbound and outbound email.
//
// Owner feature: F16 (docs/features/F16-*.md). Contract: contract/support-desk.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package email
