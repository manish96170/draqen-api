// kb:authoring

// Package article is the article service of the knowledge base (F13 KB-06, RULE-1, RULE-2, RULE-11, RULE-12, RULE-16).
//
// Create, Update (the draft autosave), Delete and Restore write; Get and List read. A write runs in one tenant transaction: the category chain
// of the target is share-locked root to leaf in one statement BEFORE the article row (the hand-off of KB-05), then the row, the draft version,
// the redirects and the events commit together. Get and List are readers: a viewer who is not an author only gets what visibility.Apply allows.
//
// File names follow the module rule of tools/lint/smallfiles (handler_, service_, repo_, types, errors, ports, doc): the rows of F13 8
// (create.go, update.go, get.go ...) are service_create.go, service_update.go, service_get.go ... here.
// Not in this package: review, publish, schedule, archive (KB-07), versions (KB-08), audience scopes (KB-09), translations (KB-13), the purge
// of the trash after 90 days, and the HTTP handlers (the contract is designed).
package article
