// Package auth implements realms, sessions, login.
//
// Owner feature: F01 (docs/features/F01-*.md). Contract: contract/auth.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package auth
