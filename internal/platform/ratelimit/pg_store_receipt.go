package ratelimit

import (
	"crypto/sha256"
	"slices"

	"github.com/google/uuid"
)

// A replayed Batch must not be applied twice, and a crash after the commit must not lose the answer. The receipt of one batch (of the buckets
// one call carries for it) is a row of consumer_inbox with a NULL workspace, the instance rows draqen_system may already read and insert (SELECT and
// INSERT on the table, workspace_id NULL by policy): it commits in the same transaction as the merges, so effect and receipt land together or not
// at all. The primary key of the table contains processed_at, so a conflict clause cannot dedupe: the bucket advisory locks (taken before the
// claim, in one order) serialise every replay of the batch, and the claim inserts only when no receipt of the last 24 hours exists. The horizon
// is that window (MaxBatchAge refuses an older UUIDv7 batch); the partition retention of the inbox is U85's decision (UNVERIFIED) and must stay at
// least 24 hours. One row per flush, not per bucket; the same Batch with another set of buckets is another receipt.
const (
	receiptConsumer = "ratelimit.merge"
	claimSQL        = `INSERT INTO consumer_inbox (consumer, event_id) SELECT 'ratelimit.merge', $1::uuid
 WHERE NOT EXISTS (SELECT 1 FROM consumer_inbox WHERE consumer = 'ratelimit.merge' AND event_id = $1::uuid AND workspace_id IS NULL
 AND processed_at > now() - interval '24 hours') RETURNING 1`
)

type uuidArg = uuid.UUID

// receiptID names the batch and the sorted buckets of one call.
func receiptID(batch string, keys []BucketKey) uuid.UUID {
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i] = string(k.Kind) + "\x00" + k.subjectID() + "\x00" + k.Dim
	}
	slices.Sort(ids)
	h := sha256.New()
	h.Write([]byte(receiptConsumer + "\x00" + batch))
	for _, id := range ids {
		h.Write([]byte("\x01" + id))
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, h.Sum(nil))
}
