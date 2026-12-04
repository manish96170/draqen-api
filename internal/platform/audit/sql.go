package audit

// Every statement of the package is a constant here. The sealer reads only audit_log (hash inputs) and writes only the four chain columns of
// audit_log, audit_chain_heads and audit_anchors; none names audit_payloads (a test scans this file for the table name).
const (
	qUnsealedWS = `SELECT workspace_id FROM audit_log WHERE sealed_at IS NULL AND workspace_id > $2 GROUP BY workspace_id ORDER BY workspace_id LIMIT $1`
	qHeadInit   = `INSERT INTO audit_chain_heads (workspace_id, last_seq, last_hash, updated_at) VALUES ($1, 0, $2, $3) ON CONFLICT (workspace_id) DO NOTHING`
	qHeadLock   = `SELECT last_seq, last_hash FROM audit_chain_heads WHERE workspace_id = $1 FOR UPDATE`
	qHeadSet    = `UPDATE audit_chain_heads SET last_seq = $2, last_hash = $3, updated_at = $4 WHERE workspace_id = $1 AND last_seq = $5`
	qMaxSeq     = `SELECT max(workspace_seq) FROM audit_log WHERE workspace_id = $1 AND workspace_seq IS NOT NULL`
	qSeqHashes  = `SELECT row_hash FROM audit_log WHERE workspace_id = $1 AND workspace_seq = $2 AND sealed_at IS NOT NULL`
	cols        = `id, created_at, workspace_id, payload_hash, actor_type, actor_id, on_behalf_of_user_id, action, level, category, target_type, target_id, outcome, metadata`
	qUnsealed   = `SELECT ` + cols + ` FROM audit_log WHERE workspace_id = $1 AND sealed_at IS NULL ORDER BY created_at, id LIMIT $2`
	qSealRows   = `UPDATE audit_log l SET workspace_seq = v.seq, prev_hash = v.prev, row_hash = v.hash, sealed_at = $1
FROM unnest($2::uuid[], $3::timestamptz[], $4::bigint[], $5::bytea[], $6::bytea[]) AS v(id, created_at, seq, prev, hash)
WHERE l.id = v.id AND l.created_at = v.created_at AND l.workspace_id = $7 AND l.sealed_at IS NULL`
	qChain = `SELECT ` + cols + `, workspace_seq, prev_hash, row_hash FROM audit_log
WHERE workspace_id = $1 AND workspace_seq IS NOT NULL AND workspace_seq >= $2 ORDER BY workspace_seq, created_at, id LIMIT $3`
	qNullSealed = `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND workspace_seq IS NULL AND (sealed_at IS NOT NULL OR row_hash IS NOT NULL OR prev_hash IS NOT NULL)`
	qAnchorAt   = `SELECT count(*) FROM audit_anchors WHERE workspace_id = $1 AND seq_to = $2 AND root_hash = $3 AND status = 'written'`
	qHeadRead   = `SELECT last_seq, last_hash FROM audit_chain_heads WHERE workspace_id = $1`
	qAnchorWS   = `SELECT h.workspace_id FROM audit_chain_heads h
WHERE h.workspace_id > $2 AND (h.last_seq > coalesce((SELECT max(a.seq_to) FROM audit_anchors a WHERE a.workspace_id = h.workspace_id AND a.status = 'written'), 0)
   OR EXISTS (SELECT 1 FROM audit_anchors a WHERE a.workspace_id = h.workspace_id AND a.status <> 'written'))
ORDER BY h.workspace_id LIMIT $1`

	qAnchorNew = `INSERT INTO audit_anchors (workspace_id, anchored_at, seq_from, seq_to, root_hash, row_count, prev_anchor_hash, s3_bucket, s3_key, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending') RETURNING id`
	qAnchorDone = `UPDATE audit_anchors SET status = 'written', s3_version_id = $2, object_lock_until = $3 WHERE id = $1 AND status <> 'written'`
	qAnchorFail = `UPDATE audit_anchors SET status = 'failed' WHERE id = $1 AND status = 'pending'`
	qAnchors    = `SELECT id, workspace_id, anchored_at, seq_from, seq_to, row_count, root_hash, prev_anchor_hash, s3_bucket, s3_key, status, s3_version_id
FROM audit_anchors WHERE workspace_id = $1 ORDER BY seq_to`
	qAnchorLock = `SELECT pg_advisory_xact_lock(hashtextextended('audit-anchor:' || $1::text, 0))`
)
