package visibility

import "github.com/manish96170/draqen-api/internal/platform/db"

// checkTx: the memo is keyed by the epoch pair of THE transaction of the ctx. A querier of another transaction (or a pool) would load, and publish under that
// pair, state the transaction of the ctx never saw (F00-U66 round 2). A TxInfo without a real transaction (fakes) is not checked.
func checkTx(ti db.TxInfo, q db.Querier) error {
	if db.TxOf(ti.Q) != nil && !db.SameTx(ti.Q, q) {
		return ErrQuerierMismatch
	}
	return nil
}
