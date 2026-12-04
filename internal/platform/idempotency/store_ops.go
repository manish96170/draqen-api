package idempotency

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	pkWhere = ` WHERE workspace_id = $1 AND credential_ref = $2 AND scope = $3 AND key = $4 AND generation = $5 AND state = 'in_progress'`

	extendSQL = `UPDATE idempotency_keys SET claimed_until = $6` + pkWhere

	checkpointSQL = `UPDATE idempotency_keys SET applied = false, chunk_results = coalesce(chunk_results, '[]'::jsonb) || to_jsonb($6::text), claimed_until = $7` + pkWhere +
		` AND jsonb_array_length(coalesce(chunk_results, '[]'::jsonb)) = $8`

	chunksSQL = `SELECT generation, state, chunk_results FROM idempotency_keys WHERE workspace_id = $1 AND credential_ref = $2 AND scope = $3 AND key = $4`

	finishSQL = `UPDATE idempotency_keys SET state = 'completed', claimed_until = NULL, response_status = $6, response_withheld = $7, resource_ref = $8,
 last_sync_id = $9, change_group_id = $10, etag = $11, response_body = $12::jsonb, response_headers = $13::jsonb` + pkWhere

	releaseDeleteSQL = `DELETE FROM idempotency_keys` + pkWhere + ` AND NOT applied AND jsonb_array_length(coalesce(chunk_results, '[]'::jsonb)) = 0`
	releaseEndSQL    = `UPDATE idempotency_keys SET claimed_until = $6` + pkWhere
)

func (s *store) claimOp(ctx context.Context, c Claim, sql string, args ...any) error {
	if !validKey(c.Key) || c.Gen < 1 {
		return ErrClaimLost
	}
	return s.tx(ctx, c.Key.Workspace, func(ctx context.Context, tx db.Tx) error {
		return one(ctx, tx, sql, c, args...)
	})
}

func one(ctx context.Context, tx db.Tx, sql string, c Claim, args ...any) error {
	a := append([]any{c.Key.Workspace, credentialRef(c.Key.Credential), c.Key.Scope, c.Key.Value, c.Gen}, args...)
	tag, err := execSQL(ctx, tx, sql, a...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrClaimLost
	}
	return nil
}

func (s *store) Extend(ctx context.Context, c Claim) error {
	return s.claimOp(ctx, c, extendSQL, s.clk.Now().Add(s.lease))
}

// sealed reports whether the events Unit of tx already allocated the sync id (DEC-2: the checkpoint is an UPDATE and must come first).
func sealed(tx db.Tx) bool {
	if t, ok := tx.(interface{ Sealed() bool }); ok && t.Sealed() {
		return true
	}
	_, done := events.From(tx).SyncID()
	return done
}

func (s *store) Checkpoint(ctx context.Context, tx db.Tx, c Claim, index int, result []byte) error {
	switch {
	case tx == nil || !validKey(c.Key) || c.Gen < 1:
		return ErrClaimLost
	case index < 0:
		return ErrCheckpointGap
	case sealed(tx):
		return ErrCheckpointAfterSeal
	}
	enc := base64.StdEncoding.EncodeToString(result)
	err := one(ctx, tx, checkpointSQL, c, enc, s.clk.Now().Add(s.lease), index)
	if !errors.Is(err, ErrClaimLost) {
		return err
	}
	var gen int64
	var state string
	var raw []byte
	r := rowSQL(ctx, tx, chunksSQL, c.Key.Workspace, credentialRef(c.Key.Credential), c.Key.Scope, c.Key.Value)
	if err := r.Scan(&gen, &state, &raw); errors.Is(err, pgx.ErrNoRows) || (err == nil && (gen != c.Gen || state != "in_progress")) {
		return ErrClaimLost
	} else if err != nil {
		return err
	}
	have, err := decodeChunks(raw)
	switch {
	case err != nil:
		return err
	case index >= len(have):
		return ErrCheckpointGap
	case !bytes.Equal(have[index], result):
		return ErrCheckpointConflict
	}
	return nil
}

// ErrInvalidStatus rejects a response status outside the HTTP range before it is stored.
var ErrInvalidStatus = errors.New("idempotency: status outside 100-599")

func (s *store) Withhold(ctx context.Context, c Claim, status int) error {
	if !ValidStatus(status) {
		return ErrInvalidStatus
	}
	return s.claimOp(ctx, c, finishSQL, int16(status), true, nil, nil, nil, nil, nil, nil) //nolint:gosec // G115: ValidStatus bounded the value to 100-599 above
}

func (s *store) Complete(ctx context.Context, c Claim, st Stored) error {
	if !ValidStatus(st.Status) {
		return ErrInvalidStatus
	}
	if len(st.Body) > maxBody {
		return s.Withhold(ctx, c, st.Status)
	}
	body, err := encodeBody(st.Body)
	if err != nil {
		return err
	}
	var hdr []byte
	if len(st.Headers) > 0 {
		if hdr, err = json.Marshal(st.Headers); err != nil {
			return err
		}
	}
	return s.claimOp(ctx, c, finishSQL, int16(st.Status), false, nilUUID(st.ResourceRef), nilInt(st.LastSyncID), nilUUID(st.ChangeGroupID), //nolint:gosec // G115: ValidStatus bounded the value to 100-599 above
		nilStr(st.ETag), body, hdr)
}

func (s *store) Release(ctx context.Context, c Claim) error {
	if !validKey(c.Key) || c.Gen < 1 {
		return ErrClaimLost
	}
	return s.tx(ctx, c.Key.Workspace, func(ctx context.Context, tx db.Tx) error {
		err := one(ctx, tx, releaseDeleteSQL, c)
		if !errors.Is(err, ErrClaimLost) {
			return err
		}
		return one(ctx, tx, releaseEndSQL, c, s.clk.Now())
	})
}
