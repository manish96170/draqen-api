package idempotency

import (
	"context"
	"crypto/rand"
	"encoding/binary"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type fencer interface{ Fence(c Claim) db.TxFence }

// FenceOf returns the fence of a claim, false for a store that cannot fence (a fake). IdempotencyMW installs it for the handler.
func FenceOf(st Store, c Claim) (db.TxFence, bool) {
	f, ok := st.(fencer)
	if !ok {
		return nil, false
	}
	return f.Fence(c), true
}

const enterSQL = `UPDATE idempotency_keys SET applied = true, claimed_until = $6` + pkWhere

type txFence struct {
	s *store
	c Claim
}

// Fence returns the db.TxFence of the claim. Every read-write transaction opened with a ctx carrying it first locks the claim row and
// checks the token (ErrClaimLost: the transaction aborts before the handler writes anything) and marks the row applied in the same
// transaction, so an effect and its mark commit or roll back together. A takeover can then never re-run a committed effect: an applied
// claim whose owner died answers replay_unavailable, and Release keeps it. Checkpoint clears the mark for the chunk it records.
func (s *store) Fence(c Claim) db.TxFence { return txFence{s, c}.enter }

func (f txFence) enter(ctx context.Context, tx db.Tx) error {
	if !validKey(f.c.Key) || f.c.Gen < 1 {
		return ErrClaimLost
	}
	return one(ctx, tx, enterSQL, f.c, f.s.clk.Now().Add(f.s.lease))
}

func newToken() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("idempotency: no randomness for a claim token")
	}
	return int64(binary.BigEndian.Uint64(b[:])>>1) | 1<<40
}
