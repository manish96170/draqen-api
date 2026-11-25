package events

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// entry is one staged event: everything copied at Emit, so later changes by the caller cannot alter it.
type entry struct {
	id, chain   uuid.UUID
	typ, vis    string
	ik, ref     string
	order       string
	at, created time.Time
	cat         CatEvent
	ev          Event // slices and maps cloned
	payload     json.RawMessage
	updated     json.RawMessage
	actor       reqctx.Actor
	meta        reqctx.Meta
	suppress    []string
}

type wire struct {
	SchemaVersion int                  `json:"schema_version"`
	ID            uuid.UUID            `json:"id"`
	Type          string               `json:"type"`
	WorkspaceID   uuid.UUID            `json:"workspace_id"`
	Entity        map[string]any       `json:"entity"`
	Scope         map[string]uuid.UUID `json:"scope,omitempty"`
	Actor         map[string]any       `json:"actor"`
	OccurredAt    time.Time            `json:"occurred_at"`
	SyncID        int64                `json:"sync_id"`
	Seq           int                  `json:"seq"`
	ChainID       uuid.UUID            `json:"chain_id"`
	Depth         int                  `json:"depth"`
	ChainRules    []uuid.UUID          `json:"chain_rules"`
	Origin        map[string]any       `json:"origin"`
	Visibility    string               `json:"visibility"`
	Audience      map[string]any       `json:"audience"`
	Internal      []string             `json:"internal_fields,omitempty"`
	Suppress      []string             `json:"suppress,omitempty"`
	Payload       json.RawMessage      `json:"payload"`
	PayloadRef    string               `json:"payload_ref,omitempty"`
	UpdatedFrom   json.RawMessage      `json:"updated_from,omitempty"`
	IK            string               `json:"idempotency_key"`
	RequestID     string               `json:"request_id,omitempty"`
	Ctx           *ctxOut              `json:"ctx,omitempty"`
}

func scopeMap(s Scope) map[string]uuid.UUID {
	m := map[string]uuid.UUID{}
	for k, v := range map[string]uuid.UUID{"team_id": s.TeamID, "project_id": s.ProjectID, "issue_id": s.IssueID, "customer_id": s.CustomerID, "user_id": s.UserID} {
		if v != uuid.Nil {
			m[k] = v
		}
	}
	return m
}

// audienceMap follows the envelope schema; team_ids is not in it (Audience.TeamIDs is frozen by U00), owner question.
func audienceMap(a Audience) map[string]any {
	m := map[string]any{"internal": a.Internal}
	for k, v := range map[string][]uuid.UUID{"customer_ids": a.Customers, "shared_user_ids": a.UserIDs, "team_ids": a.TeamIDs} {
		if len(v) > 0 {
			m[k] = v
		}
	}
	return m
}

// orderingKey implements the OS codes of events.md 3.0; a code whose scope id is missing is refused (fail closed).
func orderingKey(code string, ev Event, id, ws uuid.UUID) (string, error) {
	pick := map[string]struct {
		prefix string
		id     uuid.UUID
	}{"I": {"issue", ev.Scope.IssueID}, "T": {"team", ev.Scope.TeamID}, "U": {"user", ev.Scope.UserID}, "C": {"customer", ev.Scope.CustomerID},
		"P": {"project", ev.Scope.ProjectID}, "J": {"job", ev.Entity.ID}, "E": {ev.Entity.Type, ev.Entity.ID}}
	switch code {
	case "W":
		return "workspace:" + ws.String(), nil
	case "N":
		return "none:" + id.String(), nil
	}
	p, ok := pick[code]
	if !ok || p.id == uuid.Nil {
		return "", bad("ordering scope %q needs its id in Event.Scope", code)
	}
	return p.prefix + ":" + p.id.String(), nil
}

func (u *Unit) marshal(e *entry, syncID int64, seq int) (json.RawMessage, error) {
	ent := map[string]any{"type": e.ev.Entity.Type, "id": e.ev.Entity.ID, "key": nilIf(e.ev.Entity.Key), "version": e.ev.Entity.Version}
	act := map[string]any{"type": string(e.actor.ActorType), "id": nilID(e.actor.ActorID, e.actor.UserID), "on_behalf_of": nilID(e.actor.OnBehalfOf, uuid.Nil)}
	org := map[string]any{"type": e.meta.Origin.Type, "ref_id": nilID(e.meta.Origin.RefID, uuid.Nil), "client": nilIf(e.meta.Origin.Client)}
	rules := append([]uuid.UUID{}, e.meta.ChainRules...)
	w := wire{1, e.id, e.typ, u.ws, ent, scopeMap(e.ev.Scope), act, e.at.UTC(), syncID, seq, e.chain, e.meta.ChainDepth, rules, org, e.vis,
		audienceMap(e.ev.Audience), e.ev.InternalFields, e.suppress, e.payload, e.ref, e.updated, strings.ReplaceAll(e.ik, SyncPlaceholder, fmt.Sprint(syncID)), e.meta.RequestID, ctxWireOf(e.ev.Ctx)}
	return encode(w)
}

func nilIf(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nilID(a, b uuid.UUID) any {
	if a != uuid.Nil {
		return a
	}
	if b != uuid.Nil {
		return b
	}
	return nil
}

const outboxSQL = `INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, payload_ref, idempotency_key)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13)`

func (u *Unit) queueOutbox(b *pgx.Batch, e *entry, syncID int64, seq int) error {
	env, err := u.marshal(e, syncID, seq)
	if err != nil {
		return err
	}
	topics := append([]string{}, e.cat.Topics...)
	sort.Strings(topics)
	ik := strings.ReplaceAll(e.ik, SyncPlaceholder, fmt.Sprint(syncID))
	if len(ik) > MaxIKLen {
		return ErrMissingIK
	}
	b.Queue(outboxSQL, e.id, e.created, u.ws, syncID, seq, e.typ, e.ev.Entity.Type, e.ev.Entity.ID, e.order, topics, string(env), nilIf(e.ref), ik)
	return nil
}
