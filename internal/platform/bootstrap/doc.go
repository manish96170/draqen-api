// Package bootstrap loads env and instance config and wires the App from a Profile and Modules (F00 2.2 platform/bootstrap, section 8.12).
//
// Owner feature: F00. Implemented by U23. Build(Profile{API}) assembles only the pools the profile permits.
// Each internal/<module>/module.go implements Module. Frozen by U00: signatures only.
package bootstrap
