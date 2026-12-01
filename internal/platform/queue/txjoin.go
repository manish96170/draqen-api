package queue

// JoinsContextTx marks the queue whose Publish inserts into the transaction found in the context (db.TxInfoFrom) instead of sending on its own. The event
// relay, which fences that transaction before it commits, accepts no other queue (eventqueue.NewTxPublisher asserts this method).
func (*PG) JoinsContextTx() bool { return true }
