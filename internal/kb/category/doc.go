// kb:authoring

// Package category is the authoring service of the knowledge base categories (F13 KB-05, RULE-14, RULE-15, owner decision B78-KBPATH1).
//
// Create, Update, Move and Delete write the category tree: slug, materialised path and depth (1..MaxCategoryDepth), a numeric suffix on a
// path collision in the same transaction, the path and depth rewrite of every descendant on a rename or move, and kb_slug_redirects rows for
// the category and each descendant. List is the reader; it only goes through the visibility predicate.
//
// File names follow the module rule of tools/lint/smallfiles (handler_, service_, repo_, types, errors, ports, doc): the rows of F13 8
// (create.go, update.go, move.go, path.go ...) are service_create.go, service_move.go, service_path.go ... here.
// Not in this package: audience scopes (KB-09), moving articles on delete (KB-06) and the HTTP handlers (the contract is designed).
package category
