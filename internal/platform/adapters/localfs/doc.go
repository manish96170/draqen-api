// Package localfs is the objectstore.Store adapter for a single VM: objects live in a directory tree under one configured root (F27-I51).
//
// Layout: <root>/<bucket>/<first two hex digits of sha256(key)>/<sha256(key) hex>. A file holds the body followed by a trailer (JSON
// metadata, its length, a magic). Data and metadata are therefore one file and one atomic rename. No key byte ever becomes a path
// component, so traversal, Unicode normalisation, case folding, long keys and "a" versus "a/b" cannot collide or escape; every access
// also goes through os.Root, which refuses to follow a symlink out of the root. List reads the trailers of one bucket (cost grows with the
// object count; fine for one VM, not for millions of objects).
//
// Limits you must know: one process owns a root (no cross-process locking apart from the atomic link and rename); a local file system
// gives no WORM guarantee, so object_lock is never reported. With Config.BestEffortRetention a Put with RetainUntil is accepted anyway,
// is create-only, and overwrite or delete before the date is refused here; anyone with write access to the directory can still bypass it.
// Callers that need immutability must use the audit witness mode. Nothing here logs a path or a key.
package localfs
