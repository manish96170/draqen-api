package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type payloadRow struct {
	created                  time.Time
	actor, target, ip, agent *string
	before, after            []byte
	erased                   *time.Time
}

// payloadCanonical mirrors audit.payload_canonical (migrations 100 and 810): the same keys, the same escaping, the timestamps with six fractional
// digits, before and after as audit.canon_json prints them. A test compares it with the SQL function on awkward strings and values.
func payloadCanonical(ws, id uuid.UUID, p payloadRow) ([]byte, error) {
	var er any
	if p.erased != nil {
		er = tsString(*p.erased)
	}
	o := func(s *string) any {
		if s == nil {
			return nil
		}
		return *s
	}
	bf, err1 := jsonOrNil(p.before)
	af, err2 := jsonOrNil(p.after)
	var b bytes.Buffer
	err := canonJSON(&b, map[string]any{"actor_label": o(p.actor), "after": af, "before": bf, "created_at": tsString(p.created), "erased_at": er,
		"id": id.String(), "ip": o(p.ip), "target_label": o(p.target), "user_agent": o(p.agent), "workspace_id": ws.String()}, 0)
	return b.Bytes(), errors.Join(err1, err2, err)
}

// jsonOrNil decodes a jsonb value read as text for the canonical encoder (numbers stay json.Number); a SQL NULL is nil.
func jsonOrNil(raw []byte) (any, error) {
	if raw == nil {
		return nil, nil
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	err := dec.Decode(&v)
	return v, err
}

// checkPayloads compares the payload hash of the audit rows of one page with the payload rows. Erased: every personal column is NULL (a
// tombstone that still holds data is a finding) and the hash cannot be recomputed. Unavailable: the row was dropped by the plan setting: counted,
// never reported as verified. A row with before and after is recomputed like any other (U69).
func (v Verifier) checkPayloads(ctx context.Context, q db.Querier, rep Report, ws uuid.UUID, page []Row) (Report, error) {
	if !v.CheckPayloads || len(page) == 0 {
		return rep, nil
	}
	ids := make([]uuid.UUID, len(page))
	for i, r := range page {
		ids[i] = r.ID
	}
	rows, err := q.Query(ctx, qPayloads, ws, ids)
	if err != nil {
		return rep, err
	}
	defer rows.Close()
	have := make(map[uuid.UUID]payloadRow, len(page))
	for rows.Next() {
		var id uuid.UUID
		var p payloadRow
		if err := rows.Scan(&id, &p.created, &p.actor, &p.target, &p.ip, &p.agent, &p.before, &p.after, &p.erased); err != nil {
			return rep, err
		}
		have[id] = p
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	for _, r := range page {
		p, ok := have[r.ID]
		switch {
		case !ok || !p.created.Equal(r.CreatedAt):
			rep.PayloadsUnavailable++
		case p.erased != nil:
			if p.actor != nil || p.target != nil || p.ip != nil || p.agent != nil || p.before != nil || p.after != nil {
				return bad(rep, r.Seq, "payload of sequence %d is marked erased and still holds data", r.Seq)
			}
			rep.PayloadsErased++
		default:
			c, err := payloadCanonical(ws, r.ID, p)
			if h := sha256.Sum256(c); err != nil || !bytes.Equal(h[:], r.PayloadHash) {
				return bad(rep, r.Seq, "payload of sequence %d does not match payload_hash", r.Seq)
			}
			rep.PayloadsVerified++
		}
	}
	return rep, nil
}
