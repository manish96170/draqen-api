package ratelimit

import "github.com/google/uuid"

// A replayed Batch must not be applied twice, and a crash after the commit must not lose the answer. The receipt of one bucket of one batch is a
// row of consumer_inbox with a NULL workspace, the instance rows draqen_system may already read and insert (SELECT and INSERT on the table,
// workspace_id NULL by policy): it commits in the same transaction as the merges, so effect and receipt land together or not at all. The receipt
// is per batch and bucket, so a replay is recognised whatever the grouping of the call (subset, superset, regrouped). The primary key of the
// table contains processed_at, so a conflict clause cannot dedupe: the bucket advisory locks (taken before the claim, in one order) serialise
// every replay of a bucket, and the claim inserts only when no receipt of that id exists. There is no age bound in the lookup: a receipt answers
// for as long as the row exists (the retention of consumer_inbox, U85, which must stay at least 24 hours, UNVERIFIED). One row per bucket per
// flush (volume: a proposal awaiting owner, see the PR).
const (
	receiptConsumer = "ratelimit.merge"
	claimSQL        = `INSERT INTO consumer_inbox (consumer, event_id) SELECT 'ratelimit.merge', e FROM unnest($1::uuid[]) AS e
 WHERE NOT EXISTS (SELECT 1 FROM consumer_inbox WHERE consumer = 'ratelimit.merge' AND event_id = e AND workspace_id IS NULL) RETURNING event_id`
	haveSQL = `SELECT e FROM unnest($1::uuid[]) AS e WHERE EXISTS (SELECT 1 FROM consumer_inbox WHERE consumer = 'ratelimit.merge' AND event_id = e AND workspace_id IS NULL)`
)

func receiptID(batch string, k BucketKey) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(receiptConsumer+"\x00"+batch+"\x00"+string(k.Kind)+"\x00"+k.subjectID()+"\x00"+k.Dim))
}
