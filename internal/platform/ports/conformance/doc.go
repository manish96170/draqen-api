// Package conformance holds the shared adapter conformance suites of F27-I49. Every adapter of a port, fakes included, runs the same
// Run<Port>(t, factory): the factory returns a fresh subject, and a case runs only when the capabilities the adapter declares allow it.
// A case that needs a flag the adapter does not declare is skipped; a case that checks the refusal of an undeclared flag runs only when
// the flag is absent. Cases use ports.Kind, never provider error text.
//
// The queue suite targets the existing internal/platform/queue port, which has no capability list: the subject declares what it supports.
// Ports without a Go interface yet (scheduler, mail out, mail in) have no suite here: see doc.go of each port when it lands.
package conformance
