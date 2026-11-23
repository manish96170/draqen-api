package idempotency

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	insertSQL = `INSERT INTO idempotency_keys (workspace_id, credential_ref, scope, key, request_hash, actor_id, state, claimed_until, generation, created_at, expires_at)
 VALUES ($1, $2, $3, $4, $5, NULLIF($6::uuid, '00000000-0000-0000-0000-000000000000'), 'in_progress', $7, $10, $8, $9) ON CONFLICT DO NOTHING`
	selectSQL = `SELECT request_hash, state, claimed_until, generation, applied, response_withheld, response_status, resource_ref, last_sync_id, change_group_id,
 etag, response_body, response_headers, chunk_results, expires_at FROM idempotency_keys
 WHERE workspace_id = $1 AND credential_ref = $2 AND scope = $3 AND key = $4 FOR UPDATE NOWAIT`
	takeoverSQL = `UPDATE idempotency_keys SET generation = $7, claimed_until = $5, actor_id = NULLIF($6::uuid, '00000000-0000-0000-0000-000000000000')
 WHERE workspace_id = $1 AND credential_ref = $2 AND scope = $3 AND key = $4 RETURNING generation`
	deleteSQL = `DELETE FROM idempotency_keys WHERE workspace_id = $1 AND credential_ref = $2 AND scope = $3 AND key = $4`
)

func (s *store) begin(ctx context.Context, tx db.Tx, k Key, hash []byte, actor uuid.UUID) (Handle, error) {
	ref, now := credentialRef(k.Credential), s.clk.Now()
	for i := 0; i < 3; i++ {
		r, err := scanRow(rowSQL(ctx, tx, selectSQL, k.Workspace, ref, k.Scope, k.Value))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			gen := newToken()
			tag, err := execSQL(ctx, tx, insertSQL, k.Workspace, ref, k.Scope, k.Value, hash, actor, now.Add(s.lease), now, now.Add(keyTTL), gen)
			if err != nil {
				return Handle{}, err
			}
			if tag.RowsAffected() == 1 {
				return Handle{Claim: Claim{Key: k, Gen: gen}}, nil
			}
			continue
		case err != nil:
			return Handle{}, err
		case !now.Before(r.expires):
			if _, err := execSQL(ctx, tx, deleteSQL, k.Workspace, ref, k.Scope, k.Value); err != nil {
				return Handle{}, err
			}
			continue
		}
		return s.decide(ctx, tx, k, hash, actor, now, r)
	}
	return Handle{}, apperr.New(apperr.CodeServiceUnavailable, "")
}

func (s *store) decide(ctx context.Context, tx db.Tx, k Key, hash []byte, actor uuid.UUID, now time.Time, r row) (Handle, error) {
	switch {
	case !bytes.Equal(r.hash, hash):
		return Handle{}, conflict(apperr.CodeIdempotencyKeyReuse)
	case r.state == "completed" && r.withheld:
		return Handle{}, conflict(apperr.CodeReplayUnavailable)
	case r.state == "completed":
		st, err := r.stored()
		return Handle{Replay: &st}, err
	case r.state != "in_progress" || (r.claimed != nil && now.Before(*r.claimed)):
		return Handle{}, conflict(apperr.CodeRequestInProgress)
	}
	if r.applied {
		return Handle{}, conflict(apperr.CodeReplayUnavailable)
	}
	gen := newToken()
	err := rowSQL(ctx, tx, takeoverSQL, k.Workspace, credentialRef(k.Credential), k.Scope, k.Value, now.Add(s.lease), actor, gen).Scan(&gen)
	if err != nil {
		return Handle{}, err
	}
	cps, err := decodeChunks(r.chunks)
	return Handle{Claim: Claim{Key: k, Gen: gen}, Checkpoints: cps}, err
}
