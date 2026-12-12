// Package filter implements the filter AST v1 of F07: the per-entity field registry, Validate (registry, limits, viewer rules),
// Normalize (canonical form) and Hash (filter_hash), plus the registry endpoint. It has no database access.
//
// Owner feature: F07 (docs/features/F07-*.md). Contract: contract/views-search.yaml and contract/views-search-registry.yaml.
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package filter
