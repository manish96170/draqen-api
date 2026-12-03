package db

import (
	"reflect"

	"github.com/jackc/pgx/v5"
)

// TxOf returns the PostgreSQL transaction behind a querier handed out for a transaction (the Tx of a WithTx callback, the Querier of Read and of
// TxInfo.Q, a pgx.Tx), and nil for anything else: a pool, a connection, a fake. A pool cannot be mistaken for a transaction because it has no
// Commit and Rollback, so nothing that is not a pgx.Tx can be wrapped by QuerierOfTx.
func TxOf(q Querier) pgx.Tx {
	switch v := q.(type) {
	case *txn:
		return v.Tx
	case querierOnly:
		return TxOf(v.Querier)
	case pgx.Tx:
		return v
	}
	return nil
}

// QuerierOfTx is the TxInfo.Q of a pgx transaction opened outside WithTx (tests, tools): the typed argument keeps a pool out.
func QuerierOfTx(tx pgx.Tx) Querier { return querierOnly{tx} }

// SameTx reports whether a and b are statements of the same real transaction; false when either is not a transaction handle.
func SameTx(a, b Querier) bool {
	x, y := TxOf(a), TxOf(b)
	if x == nil || y == nil {
		return false
	}
	if t := reflect.TypeOf(x); t != reflect.TypeOf(y) || !t.Comparable() {
		return false
	}
	return x == y
}
