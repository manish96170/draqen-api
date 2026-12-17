// Package visibility is the single implementation of the KB audience predicate (F13 8.3, RULE-3, RULE-18) and of the Viewer the
// predicate is built for.
//
// File names follow the module rule of tools/lint/smallfiles (handler_, service_, repo_, types, errors, doc): the row names
// predicate.go and viewer.go, they are repo_predicate.go and types_viewer.go here.
//
// Use: for every query on kb_articles that serves a reader, call Apply(q, viewer, "a") (or Article(v, "a") inside sqlb.And) and AND the
// returned text into the WHERE clause; for kb_categories use ApplyCategory / Category. The predicate carries its own sub-selects on
// kb_categories and kb_audience_scopes, so the caller needs no joins. Authoring queries (drafts, review queue) do not use it.
package visibility
