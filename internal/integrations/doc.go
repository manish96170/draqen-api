// Package integrations implements git, Slack, Teams.
//
// Owner feature: F20 (docs/features/F20-*.md). Contract: contract/integrations.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package integrations
