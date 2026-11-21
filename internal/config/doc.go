// Package config implements workspace, teams, blueprints, config drafts.
//
// Owner feature: F03 (docs/features/F03-*.md). Contract: contract/config.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package config
