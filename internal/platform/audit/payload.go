package audit

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/netip"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const maxLabel = 256

// payloadNS is the namespace of IdempotencyID.
func payloadNS() uuid.UUID { return uuid.MustParse("6ba7b8f0-9dad-11d1-80b4-00c04fd430c8") }

// ErrInvalidEntry is returned for an entry that cannot be written before any SQL runs.
var ErrInvalidEntry = errors.New("audit: invalid payload entry")

// Entry is one audit row with the personal part (06 12.2a). Meta holds ids and enums only (audit.check_metadata). The label, address and user agent
// fields and Before and After are personal or free text: they are written to audit_payloads only, never to audit_log.
type Entry struct {
	ID                                 uuid.UUID // idempotency key; the zero value asks for a fresh id
	Action, Level, Outcome, TargetType string
	TargetID                           uuid.UUID
	Meta                               map[string]any
	ActorLabel, TargetLabel, UserAgent string
	IP                                 netip.Addr
	Before, After                      json.RawMessage // redacted and bounded by Redact before they leave the process
}

// Written reports which row a Write answered with: Inserted is false when the idempotency id was already written in this workspace.
type Written struct {
	ID       uuid.UUID
	Inserted bool
}

// IdempotencyID derives the idempotency key of a retried operation: the same workspace, request id, action and target always give the same id (F22
// RULE-2), so a retry whose first attempt committed writes nothing. The parts are length-prefixed, so ("ab","c") and ("a","bc") differ.
func IdempotencyID(ws uuid.UUID, requestID, action string, target uuid.UUID) uuid.UUID {
	var b []byte
	for _, p := range []string{ws.String(), requestID, action, target.String()} {
		b = binary.BigEndian.AppendUint32(b, uint32(len(p))) //nolint:gosec // G115: the length of a short identifier
		b = append(b, p...)
	}
	return uuid.NewSHA1(payloadNS(), b)
}

func nilIfZero(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func rawOrNil(r json.RawMessage) any {
	if r == nil {
		return nil
	}
	return string(r)
}

// WritePayload writes the audit row and its payload in the caller's transaction (RULE-1: a failure fails the caller's change). The caller's role is
// draqen_app, which has no INSERT on either table: the definer function is the only way in. Redaction, truncation and the size bounds run here first;
// the function checks the bounds and secret-like keys again.
func WritePayload(ctx context.Context, q db.Querier, e Entry) (Written, error) {
	if e.Action == "" || len(e.Action) > 128 {
		return Written{}, ErrInvalidEntry
	}
	before, err := Redact(e.Before)
	if err != nil {
		return Written{}, err
	}
	after, err := Redact(e.After)
	if err != nil {
		return Written{}, err
	}
	meta := []byte("{}")
	if e.Meta != nil {
		if meta, err = json.Marshal(e.Meta); err != nil {
			return Written{}, err
		}
	}
	var ip, target, id any
	if e.IP.IsValid() {
		ip = e.IP.WithZone("").Unmap().String()
	}
	if e.TargetID != uuid.Nil {
		target = e.TargetID.String()
	}
	if e.ID != uuid.Nil {
		id = e.ID.String()
	}
	var w Written
	err = q.QueryRow(ctx, qWritePayload, e.Action, nilIfZero(e.Level), nilIfZero(e.Outcome), nilIfZero(e.TargetType), target, string(meta), id,
		nilIfZero(Cut(e.ActorLabel, maxLabel)), nilIfZero(Cut(e.TargetLabel, maxLabel)), ip, nilIfZero(Cut(e.UserAgent, maxLabel)),
		rawOrNil(before), rawOrNil(after)).Scan(&w.ID, &w.Inserted)
	return w, err
}
