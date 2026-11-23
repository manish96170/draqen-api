package db

import "context"

// TxFence is a check every read-write tenant transaction opened with a ctx that carries it must pass before its callback runs. It runs
// inside the transaction right after app.set_context (so before any business statement and before events.Seal, DEC-2) and holds its
// locks until commit; an error aborts the transaction with the callback never run. The idempotency claim is the user: a stale owner
// stops before it can write, and the claim row is locked until the business effect commits (F00 RULE-13).
type TxFence func(ctx context.Context, tx Tx) error

type fenceKey struct{}

func WithTxFence(ctx context.Context, f TxFence) context.Context {
	return context.WithValue(ctx, fenceKey{}, f)
}

// WithoutTxFence is for code that runs its own transactions inside a fenced request (the fence owner itself).
func WithoutTxFence(ctx context.Context) context.Context {
	return context.WithValue(ctx, fenceKey{}, TxFence(nil))
}

func txFenceFrom(ctx context.Context) TxFence {
	f, _ := ctx.Value(fenceKey{}).(TxFence)
	return f
}
