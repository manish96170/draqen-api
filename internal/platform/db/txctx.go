package db

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// TxInfo is what WithTx and Read put into the ctx handed to their callback, taken from the SAME transaction's app.set_context result:
// the workspace and user the GUCs were set for, their epoch pair, and the transaction's Querier. Authorization reads the pair from here
// and nowhere else, so a decision is always validated against the state of the transaction it runs in.
type TxInfo struct {
	Workspace, User uuid.UUID
	Epochs          reqctx.Epochs // zero for System transactions and actors without a membership row
	Q               Querier
	// Writes is true when the transaction can write (not ReadOnly): it may hold uncommitted access changes, so the shared authorization and visibility
	// caches are neither read nor filled from it (F00-U66; the zero value of a hand-built TxInfo stays cacheable, WithTx and the fakes set it).
	Writes bool
	// Local is the scratch slot of this transaction attempt, created by WithTxInfo (authzepoch keeps its bump order there).
	Local *TxLocal
}

// TxLocal holds one value that lives and dies with a transaction attempt; Mu guards V.
type TxLocal struct {
	Mu sync.Mutex
	V  any
}

type txInfoKey struct{}

// WithTxInfo is called by the DB implementation (and the fake) after set_context, once per transaction attempt (retries start afresh).
func WithTxInfo(ctx context.Context, ti TxInfo) context.Context {
	if ti.Local == nil {
		ti.Local = new(TxLocal)
	}
	return context.WithValue(ctx, txInfoKey{}, ti)
}

// TxInfoFrom returns false outside a WithTx/Read callback.
func TxInfoFrom(ctx context.Context) (TxInfo, bool) {
	ti, ok := ctx.Value(txInfoKey{}).(TxInfo)
	return ti, ok
}
