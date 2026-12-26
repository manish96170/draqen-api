// kb:authoring

// Package scopes holds the audience-scope logic shared by the article and category services (F13 RULE-3): normalisation, validation of the
// scope ids and the SQL of kb_audience_scopes. Callers pass their own transaction and hold the target lock.
package scopes
