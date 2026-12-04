package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Row holds exactly the audit_log columns that are hash inputs (06 12.2). session_id, elevation_id and request_id are not inputs by the spec text.
type Row struct {
	ID                uuid.UUID
	CreatedAt         time.Time
	WorkspaceID       uuid.UUID
	Seq               int64
	ActorType         string
	ActorID           *uuid.UUID
	OnBehalfOfUserID  *uuid.UUID
	Action            string
	Level             string
	Category          string
	TargetType        *string
	TargetID          *uuid.UUID
	Outcome           string
	PayloadHash       []byte
	Metadata          []byte
	PrevHash, RowHash []byte
}

// Genesis is the chain input of the first row of a workspace: sha256("draqen-audit-genesis" || workspace id in canonical lower-case text).
func Genesis(ws uuid.UUID) []byte { return sum([]byte("draqen-audit-genesis"), []byte(ws.String())) }

func uidOrNil(u *uuid.UUID) any {
	if u == nil {
		return nil
	}
	return u.String()
}

func strOrNil(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// Canonical is the RFC 8785 encoding of the fields of row_hash with workspace_seq set to seq. The hash input is prev (32 bytes) || Canonical.
func (r Row) Canonical(seq int64) ([]byte, error) {
	var meta any
	dec := json.NewDecoder(bytes.NewReader(r.Metadata))
	dec.UseNumber()
	if err := dec.Decode(&meta); err != nil {
		return nil, fmt.Errorf("%w: metadata: %v", ErrNotCanonical, err)
	}
	if _, ok := meta.(map[string]any); !ok {
		return nil, fmt.Errorf("%w: metadata is not an object", ErrNotCanonical)
	}
	m := map[string]any{
		"id": r.ID.String(), "created_at": tsString(r.CreatedAt), "workspace_id": r.WorkspaceID.String(), "workspace_seq": seq,
		"actor_type": r.ActorType, "actor_id": uidOrNil(r.ActorID), "on_behalf_of_user_id": uidOrNil(r.OnBehalfOfUserID),
		"action": r.Action, "level": r.Level, "category": r.Category, "target_type": strOrNil(r.TargetType), "target_id": uidOrNil(r.TargetID),
		"outcome": r.Outcome, "payload_hash": hexOrNil(r.PayloadHash), "metadata": meta,
	}
	var b bytes.Buffer
	if err := canonJSON(&b, m, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Hash is row_hash = sha256(prev || Canonical(seq)); prev must be 32 bytes.
func (r Row) Hash(prev []byte, seq int64) ([]byte, error) {
	if len(prev) != 32 {
		return nil, fmt.Errorf("%w: previous hash has %d bytes", ErrNotCanonical, len(prev))
	}
	c, err := r.Canonical(seq)
	if err != nil {
		return nil, err
	}
	return sum(prev, c), nil
}
