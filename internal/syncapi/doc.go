// Package syncapi implements sync bootstrap and delta endpoints.
//
// Owner feature: F17 (docs/features/F17-*.md). Contract: contract/notifications-realtime.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package syncapi
