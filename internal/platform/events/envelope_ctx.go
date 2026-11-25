package events

import (
	"slices"

	"github.com/google/uuid"
)

// EventCtx is the security context of an event, written by the producer (eventproj, R2-S2): the strictest security level among the issues the
// body embeds or references, and all referenced levels when there are several. The zero value says "no restricted issue is referenced"; a nil
// Event.Ctx says nothing was computed, which an egress consumer must treat as not deliverable for an issue-related event (see AllowEgress).
type EventCtx struct {
	SecurityLevelID      uuid.UUID
	RefsSecurityLevelIDs []uuid.UUID
}

type ctxOut struct {
	Level *uuid.UUID  `json:"security_level_id"`
	Refs  []uuid.UUID `json:"refs_security_level_ids"`
}

func ctxWireOf(c *EventCtx) *ctxOut {
	if c == nil {
		return nil
	}
	o := &ctxOut{Refs: append([]uuid.UUID{}, c.RefsSecurityLevelIDs...)}
	if c.SecurityLevelID != uuid.Nil {
		l := c.SecurityLevelID
		o.Level = &l
	}
	return o
}

func cloneCtx(c *EventCtx) *EventCtx {
	if c == nil {
		return nil
	}
	return &EventCtx{c.SecurityLevelID, append([]uuid.UUID(nil), c.RefsSecurityLevelIDs...)}
}

// checkCtx refuses an ambiguous context: referenced levels without a strictest one, or a strictest one that is not among them.
func checkCtx(c *EventCtx) error {
	if c == nil {
		return nil
	}
	for _, r := range c.RefsSecurityLevelIDs {
		if r == uuid.Nil {
			return bad("ctx.refs_security_level_ids holds a nil id")
		}
	}
	if len(c.RefsSecurityLevelIDs) > 0 && (c.SecurityLevelID == uuid.Nil || !slices.Contains(c.RefsSecurityLevelIDs, c.SecurityLevelID)) {
		return bad("ctx.security_level_id must be one of ctx.refs_security_level_ids")
	}
	return nil
}
