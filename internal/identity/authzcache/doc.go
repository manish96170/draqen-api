// Package authzcache implements authz.SnapshotLoader (F02-03) over the identity tables, with a versioned, bounded, process-local cache.
//
// Reads run on the Querier the platform hands out (draqen_app, tenant GUCs set, RLS applies). Every call first reads the epoch pair and the
// two status columns of the epoch-less tables (workspaces.status, users.status) in one statement; cached snapshots are keyed by the exact
// pair, so a snapshot older than the pair of the current read is never served. Only read-only transactions that the DB layer can name fill
// or use the cache (db.TxInfo.Cacheable), concurrent loads of one key run once, errors and deny snapshots are never cached.
//
// File names deviate from the unit row (snapshot, loader, actorview, version, cache, whatif) because the smallfiles lint allows only
// handler_, service_, repo_, types, errors and doc names for module files; each name below says which row file it carries.
package authzcache
