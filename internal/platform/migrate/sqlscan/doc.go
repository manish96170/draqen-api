// Package sqlscan is a conservative PostgreSQL tokenizer and statement splitter for migration files.
//
// Owner feature: F00 (docs/features/F00-platform-kit.md section 8.6, unit U06). It replaces pg_query_go
// (cgo) and FAILS CLOSED: input it cannot tokenize (unterminated quote or comment, psql meta command,
// U&"..." identifier, BEGIN ATOMIC body, a marker comment inside a statement) is an error, never a guess.
package sqlscan
