// Package providers is the provider layer of the translation module (F24-05): the Translator interface, the error
// classes, a registry, a fallback chain with a circuit breaker per provider, and the privacy filter. It is a pure
// library: no database, no tenancy, no wiring. It never logs or stores segment text.
package providers
