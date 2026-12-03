package db

import "github.com/jackc/pgx/v5"

// TxOf returns the PostgreSQL transaction behind a querier handed out for a transaction (the Tx of a WithTx callback, the Querier of Read and of
// TxInfo.Q, a pgx.Tx, a decorator that exposes it through Raw() pgx.Tx), and nil for anything else: a pool, a connection, an opaque wrapper, a fake. A pool
// cannot be mistaken for a transaction because it has no Commit and Rollback.
func TxOf(q Querier) pgx.Tx {
	switch v := q.(type) {
	case *txn:
		return v.Tx
	case querierOnly:
		return TxOf(v.Querier)
	case interface{ Raw() pgx.Tx }:
		if r := v.Raw(); r != nil {
			return TxOf(r)
		}
	}
	if tx, ok := q.(pgx.Tx); ok {
		return tx
	}
	return nil
}

// QuerierOfTx is the TxInfo.Q of a pgx transaction opened outside WithTx (tests, tools): the typed argument keeps a pool out.
func QuerierOfTx(tx pgx.Tx) Querier { return querierOnly{tx} }

// connOf is the connection of a real transaction: a connection holds one transaction at a time, so it names the transaction for the handle itself, its
// decorators and its savepoint handles alike. A handle that cannot tell (a fake without a connection) has none.
func connOf(q Querier) (c *pgx.Conn) {
	tx := TxOf(q)
	if tx == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			c = nil
		}
	}()
	return tx.Conn()
}

// SameTx reports whether a and b are statements of the same real transaction; false when either is not a transaction handle.
func SameTx(a, b Querier) bool {
	x := connOf(a)
	return x != nil && x == connOf(b)
}
