// Package filter implements the filter AST v1 of F07: the per-entity field registry, Validate (registry, limits, viewer rules),
// Normalize (canonical form) and Hash (filter_hash), plus the HTTP endpoints: registry, parse and validate. Only the custom field adapter reads the database. suggestFilterValues is
// designed (no value source has a visibility-safe production reader yet).
//
// Owner feature: F07 (docs/features/F07-*.md). Contract: contract/views-search.yaml, views-search-registry.yaml and views-search-filters.yaml.
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
package filter
