package events

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

// EnvelopeMeta is the part of the stored envelope (events.md section 2) that Envelope did not carry. A consumer that forwards or projects an
// event (webhooks, notifications, SSE, SIEM) needs it to check visibility, audience and the issue security level (R2-S2, F19 RULE-13) without
// rereading the outbox. Raw is the complete stored envelope; the typed fields are decoded from it.
type EnvelopeMeta struct {
	Visibility     string
	Audience       Audience
	InternalFields []string
	Suppress       []string
	Scope          Scope
	Origin         EnvOrigin
	ChainRules     []uuid.UUID
	UpdatedFrom    json.RawMessage
	PayloadRef     string // non-empty: the payload was spilled (> 200 KB); Payload then holds the resolved body only when a PayloadResolver ran
	Ctx            EnvCtx
	Raw            json.RawMessage
}

// EnvOrigin is the envelope origin (type, ref_id, client).
type EnvOrigin struct {
	Type   string
	RefID  uuid.UUID
	Client string
}

// EnvCtx is the `ctx` object of the envelope. Present is false when the producer wrote none: an egress consumer must then treat an event whose
// type embeds or references an issue as not deliverable (fail closed, R2-S2).
type EnvCtx struct {
	Present              bool
	SecurityLevelID      *uuid.UUID
	RefsSecurityLevelIDs []uuid.UUID
	Raw                  json.RawMessage
}

type metaWire struct {
	Ctx        json.RawMessage      `json:"ctx"`
	Scope      map[string]uuid.UUID `json:"scope"`
	Visibility string               `json:"visibility"`
	Audience   struct {
		Internal  bool        `json:"internal"`
		Customers []uuid.UUID `json:"customer_ids"`
		UserIDs   []uuid.UUID `json:"shared_user_ids"`
		TeamIDs   []uuid.UUID `json:"team_ids"`
	} `json:"audience"`
	Internal []string        `json:"internal_fields"`
	Suppress []string        `json:"suppress"`
	Updated  json.RawMessage `json:"updated_from"`
	Ref      string          `json:"payload_ref"`
	Rules    []uuid.UUID     `json:"chain_rules"`
	Origin   struct {
		Type   string     `json:"type"`
		RefID  *uuid.UUID `json:"ref_id"`
		Client *string    `json:"client"`
	} `json:"origin"`
}

type ctxWire struct {
	Level *uuid.UUID  `json:"security_level_id"`
	Refs  []uuid.UUID `json:"refs_security_level_ids"`
}

var suppressValues = map[string]bool{"notifications": true, "rules": true, "webhooks": true, "sla": true, "sync": true, "analytics": true}

// decodeMeta decodes the stored envelope; anything malformed (an unknown suppress value, a bad ctx) is an error, so the caller fails closed.
func decodeMeta(raw []byte) (EnvelopeMeta, error) {
	var w metaWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return EnvelopeMeta{}, err
	}
	m := EnvelopeMeta{Visibility: w.Visibility, InternalFields: w.Internal, Suppress: w.Suppress, UpdatedFrom: w.Updated, PayloadRef: w.Ref, ChainRules: w.Rules,
		Raw: append(json.RawMessage(nil), raw...)}
	m.Audience = Audience{Internal: w.Audience.Internal, UserIDs: w.Audience.UserIDs, TeamIDs: w.Audience.TeamIDs, Customers: w.Audience.Customers}
	m.Scope = Scope{TeamID: w.Scope["team_id"], ProjectID: w.Scope["project_id"], IssueID: w.Scope["issue_id"], CustomerID: w.Scope["customer_id"], UserID: w.Scope["user_id"]}
	m.Origin = EnvOrigin{Type: w.Origin.Type}
	if w.Origin.RefID != nil {
		m.Origin.RefID = *w.Origin.RefID
	}
	if w.Origin.Client != nil {
		m.Origin.Client = *w.Origin.Client
	}
	for _, s := range w.Suppress {
		if !suppressValues[s] {
			return EnvelopeMeta{}, errBadMeta
		}
	}
	if len(w.Ctx) > 0 && string(w.Ctx) != "null" {
		var c ctxWire
		if err := json.Unmarshal(w.Ctx, &c); err != nil {
			return EnvelopeMeta{}, err
		}
		m.Ctx = EnvCtx{Present: true, SecurityLevelID: c.Level, RefsSecurityLevelIDs: c.Refs, Raw: append(json.RawMessage(nil), w.Ctx...)}
	}
	return m, nil
}

var errBadMeta = errors.New("unknown suppress value")

// suppressKey is the suppress value that mutes a queue, or "" for a queue no value mutes (events.md 3.x, D-evt-5).
func suppressKey(queue string) string {
	switch queue {
	case "events-notifications", "notify-email", "notify-slack", "notify-teams", "notify-push":
		return "notifications"
	case "events-rules":
		return "rules"
	case "events-webhooks":
		return "webhooks"
	case "events-sla":
		return "sla"
	case "events-sync":
		return "sync"
	case "events-analytics":
		return "analytics"
	}
	return ""
}

func suppressed(m EnvelopeMeta, queue string) bool {
	k := suppressKey(queue)
	for _, s := range m.Suppress {
		if k != "" && s == k {
			return true
		}
	}
	return false
}
