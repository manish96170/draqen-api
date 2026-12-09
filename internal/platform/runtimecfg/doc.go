// Package runtimecfg is the typed model, strict loader and validator of the runtime configuration file draqen.yaml (portability.md 6.3, F27-I48).
//
// Precedence is defaults < file < environment (DRAQEN__SECTION__KEY, and DRAQEN_PROFILE). Secrets never appear inline: a *_ref field holds a URI
// (env://, file://, ssm://, gcpsm://, ocivault://, vault://) that a later unit resolves. The owner (migrate) DSN and the libpq variables have no
// field here: the file is not a way around the bootstrap profile rules. Nothing in this package reads the process environment or the file system
// on its own: callers pass an environ slice and, for the file, a path.
package runtimecfg
