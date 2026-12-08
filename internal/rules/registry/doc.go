// Package registry holds the code-level registries of F18 8.4: triggers, actions, smart-value namespaces and filter names.
// A Registry is built once, validated, and never changes afterwards; its order is the order of declaration. It also is the
// static leaf registry the publish-time taint check reads (smart.Taints).
package registry
