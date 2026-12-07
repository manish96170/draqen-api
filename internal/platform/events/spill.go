package events

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const (
	MaxTextBytes    = 16 << 10  // longer strings are truncated, text_truncated=true (F00 2.2, RULE-10)
	MaxPayloadBytes = 200 << 10 // larger payloads spill to the object store, payload_ref (F00 2.2, RULE-10)
	spillTimeout    = 10 * time.Second
)

var ErrSpillUnavailable = errors.New("events: payload over 200 KB and no object store configured")

// SpillPrefix is the key prefix of every spilled payload of workspace ws; a resolver refuses a reference outside it.
func SpillPrefix(ws uuid.UUID) string { return "_system/outbox/" + ws.String() + "/" }

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// preparePayload marshals once, enforces the object shape with the v key, and truncates long strings.
func preparePayload(p any) (json.RawMessage, error) {
	raw, err := encode(p)
	if err != nil {
		return nil, bad("payload cannot be marshalled")
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&m) != nil || m == nil {
		return nil, ErrNoPayloadV
	}
	if v, ok := m["v"]; !ok || v == nil {
		return nil, ErrNoPayloadV
	}
	if len(raw) > MaxTextBytes && truncate(m) {
		return encode(m)
	}
	return raw, nil
}

// truncate cuts every string longer than MaxTextBytes at a rune boundary and sets text_truncated on the enclosing object.
func truncate(v any) bool {
	changed := false
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok && len(s) > MaxTextBytes {
				x[k], x["text_truncated"], changed = cut(s), true, true
			} else if truncate(e) {
				changed = true
			}
		}
	case []any:
		for i, e := range x {
			if s, ok := e.(string); ok && len(s) > MaxTextBytes {
				x[i], changed = cut(s), true
			} else if truncate(e) {
				changed = true
			}
		}
	}
	return changed
}

func cut(s string) string {
	n := MaxTextBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// spill stores the payload of an envelope over the limit and returns the key; the envelope then carries only {"v": ...}. It runs at Emit time, before
// the sync_id allocation (no I/O may follow it), so a rolled-back transaction can leave an orphan object (key by event id, lifecycle expiry).
func (u *Unit) spill(ctx context.Context, id uuid.UUID, raw json.RawMessage, at time.Time) (json.RawMessage, string, error) {
	if u.deps.Store == nil {
		return nil, "", ErrSpillUnavailable
	}
	if len(raw) > MaxSpillBytes {
		return nil, "", bad("payload over the %d byte spill limit", MaxSpillBytes)
	}
	var head struct{ V json.RawMessage }
	_ = json.Unmarshal(raw, &head)
	key := fmt.Sprintf("%s%s/%s.json", SpillPrefix(u.ws), at.UTC().Format("2006-01-02"), id)
	ctx, cancel := context.WithTimeout(ctx, spillTimeout)
	defer cancel()
	if _, err := u.deps.Store.Put(ctx, objectstore.Files, key, bytes.NewReader(raw), objectstore.PutOpts{ContentType: "application/json"}); err != nil {
		return nil, "", &dbFailure{op: "payload spill", cause: err}
	}
	return json.RawMessage(`{"v":` + string(head.V) + `}`), key, nil
}

// envelopeSize is the encoded size of the full envelope with the widest sync_id and seq, the figure the 200 KB limit applies to (06 9.2).
func (u *Unit) envelopeSize(e *entry) (int, error) {
	env, err := u.marshal(e, math.MaxInt64, math.MaxInt32)
	return len(env), err
}
