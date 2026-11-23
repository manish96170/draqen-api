package idempotency

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type row struct {
	hash         []byte
	state        string
	claimed      *time.Time
	gen          int64
	applied      bool
	withheld     bool
	status       *int16
	ref, group   *uuid.UUID
	syncID       *int64
	etag         *string
	body, header []byte
	chunks       []byte
	expires      time.Time
}

func scanRow(r pgx.Row) (row, error) {
	var x row
	err := r.Scan(&x.hash, &x.state, &x.claimed, &x.gen, &x.applied, &x.withheld, &x.status, &x.ref, &x.syncID, &x.group, &x.etag, &x.body, &x.header, &x.chunks, &x.expires)
	return x, err
}

// bodyEnvelope keeps arbitrary response bytes in the jsonb column.
type bodyEnvelope struct {
	V int    `json:"v"`
	B string `json:"b"`
}

func encodeBody(b []byte) ([]byte, error) {
	if b == nil {
		return nil, nil
	}
	return json.Marshal(bodyEnvelope{V: 1, B: base64.StdEncoding.EncodeToString(b)})
}

func (r row) stored() (Stored, error) {
	st := Stored{ChunkResults: r.chunks}
	if r.status == nil {
		return st, errors.New("idempotency: completed row without a status")
	}
	st.Status = int(*r.status)
	if r.ref != nil {
		st.ResourceRef = *r.ref
	}
	if r.group != nil {
		st.ChangeGroupID = *r.group
	}
	if r.syncID != nil {
		st.LastSyncID = *r.syncID
	}
	if r.etag != nil {
		st.ETag = *r.etag
	}
	if len(r.header) > 0 {
		if err := json.Unmarshal(r.header, &st.Headers); err != nil {
			return st, err
		}
	}
	if len(r.body) > 0 {
		var e bodyEnvelope
		if err := json.Unmarshal(r.body, &e); err != nil || e.V != 1 {
			return st, errors.New("idempotency: stored body is not a v1 envelope")
		}
		b, err := base64.StdEncoding.DecodeString(e.B)
		if err != nil {
			return st, err
		}
		st.Body = b
	}
	return st, nil
}

func decodeChunks(raw []byte) ([][]byte, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var enc []string
	if err := json.Unmarshal(raw, &enc); err != nil {
		return nil, err
	}
	out := make([][]byte, len(enc))
	for i, e := range enc {
		b, err := base64.StdEncoding.DecodeString(e)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}
