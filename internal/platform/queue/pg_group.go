package queue

// groupGate keeps rows with an equal group key (same queue and workspace) serial and in creation order: a row is claimable only when no
// row of its group runs and it is the oldest queued row of the group (UUIDv7 ids sort by creation). The gate alone cannot see an
// uncommitted claim or an uncommitted earlier enqueue, so the claim transaction takes the advisory lock of the group and evaluates the
// gate again before it moves the row to running (pg_claim.go). An earlier row that commits after a later row was claimed runs after it:
// order is by commit, one at a time. A running row blocks its group until it finishes or the reaper re-queues it.
const groupGate = `(j.group_key IS NULL OR (
  NOT EXISTS (SELECT 1 FROM jobs g WHERE g.queue = j.queue AND g.group_key = j.group_key
              AND g.workspace_id IS NOT DISTINCT FROM j.workspace_id AND g.state = 'running')
  AND NOT EXISTS (SELECT 1 FROM jobs h WHERE h.queue = j.queue AND h.group_key = j.group_key
              AND h.workspace_id IS NOT DISTINCT FROM j.workspace_id AND h.state = 'queued' AND h.id < j.id)))`
