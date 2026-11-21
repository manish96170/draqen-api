// Package incomingwh implements incoming webhooks.
//
// Owner feature: F19 (docs/features/F19-*.md). Contract: contract/webhooks-apikeys-oauth.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package incomingwh
