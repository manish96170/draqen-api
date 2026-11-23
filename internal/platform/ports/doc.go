// Package ports holds the capability types shared by every cloud port (portability.md sections 3.1 to 3.2, ADR-014).
//
// Owner feature: F27 (unit I47). Interfaces and fakes only: no provider SDK, no network, no import of any package outside the standard
// library and internal/platform (enforced by imports_test.go; lint I59 enforces the same tree-wide). Provider code lives in
// internal/platform/adapters/<provider>/. The subpackages objectstore, keybox, secretstore, pushfan and aiprov freeze the signatures of
// portability.md 3.3, 3.7, 3.8 and 3.10; a change to a signature needs a PR to the F27 owners.
//
// Rules: callers branch on Caps, never on Provider(); a missing capability is reported as ErrUnsupported, never ignored; secret values
// (plain data keys, secret store values) never appear in an error, a log line or a fmt verb of a fake.
package ports
