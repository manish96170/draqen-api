package events

import (
	"errors"
	"fmt"
	"strings"
)

// CatEvent is the part of a catalogue row the unit needs; the rows come from the generated internal/gen/eventcat (see Catalogue).
type CatEvent struct {
	Type, Visibility, Idempotency, Ordering string
	Audit                                   bool
	Topics                                  []string
}

// Catalogue looks an event type up in the generated catalogue; the zero Deps has none, so every Emit is refused (fail closed).
// The build-tagged adapter EventcatCatalogue (catalog_eventcat.go) wraps internal/gen/eventcat, which is generated and not committed.
type Catalogue func(eventType string) (CatEvent, bool)

var (
	ErrUnknownType      = errors.New("events: type is not in the event catalogue")
	ErrMissingIK        = errors.New("events: idempotency key missing or malformed")
	ErrForeignWorkspace = errors.New("events: workspace differs from the transaction workspace")
	ErrNoTxContext      = errors.New("events: no transaction context (run inside db.WithTx)")
	ErrAuditRequired    = errors.New("events: the catalogue marks this type AU, Event.Audit is required")
	ErrInvalid          = errors.New("events: invalid event")
	ErrNoPayloadV       = errors.New("events: payload must be a JSON object with a v key")
	ErrNothingStaged    = errors.New("events: nothing staged, no sync_id allocated")
	ErrNoCatalogue      = errors.New("events: no catalogue configured")
)

var (
	suppressSet = set("notifications", "rules", "webhooks", "sla", "sync", "analytics")
	originSet   = set("ui", "api", "mcp", "cli", "rule", "loop", "import", "sync", "git", "chat", "email", "portal", "scheduler", "system", "undo", "macro", "publish")
	actionSet   = set("create", "update", "remove")
	levelSet    = set("log", "security")
	outcomeSet  = set("success", "denied", "failure")
	channelSet  = set("ws", "inbox", "user", "sys")
	chanPrefix  = []string{"issue:", "queue:", "job:"}
)

func set(v ...string) map[string]bool {
	m := make(map[string]bool, len(v))
	for _, s := range v {
		m[s] = true
	}
	return m
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

func validChannel(c string) bool {
	if channelSet[c] {
		return true
	}
	for _, p := range chanPrefix {
		if strings.HasPrefix(c, p) && len(c) > len(p) && printable(c) {
			return true
		}
	}
	return false
}

// check validates ev against the catalogue and returns the catalogue row and the resolved visibility (RULE-10, F00 2.2).
func (u *Unit) check(ev *Event) (CatEvent, string, error) {
	if u.deps.Catalogue == nil {
		return CatEvent{}, "", ErrNoCatalogue
	}
	cat, ok := u.deps.Catalogue(ev.Type)
	if !ok {
		return cat, "", fmt.Errorf("%w: %q", ErrUnknownType, ev.Type)
	}
	if ev.Entity.Type == "" || ev.Entity.ID == ([16]byte{}) {
		return cat, "", bad("entity type and id are required")
	}
	if cat.Idempotency != "n/a" {
		k := fullIK(ev.Type, ev.IdempotencyKey)
		if strings.TrimSpace(ev.IdempotencyKey) == "" || !printable(k) || len(k) > MaxIKLen-len(SyncPlaceholder)+20 {
			return cat, "", ErrMissingIK
		}
	}
	if cat.Audit && ev.Audit == nil {
		return cat, "", ErrAuditRequired
	}
	vis := ev.Visibility
	if vis == "" {
		vis = "internal"
		if cat.Visibility == "customer" {
			vis = "customer"
		}
	}
	if vis != "internal" && vis != "customer" || vis == "customer" && cat.Visibility != "customer" {
		return cat, "", bad("visibility %q is not allowed for this type", vis)
	}
	if vis == "customer" && !ev.Audience.Internal && len(ev.Audience.Customers) == 0 && len(ev.Audience.UserIDs) == 0 && len(ev.Audience.TeamIDs) == 0 {
		return cat, "", bad("customer visibility needs an audience")
	}
	for _, s := range ev.Suppress {
		if !suppressSet[s] {
			return cat, "", bad("unknown suppress value")
		}
	}
	if err := checkCtx(ev.Ctx); err != nil {
		return cat, "", err
	}
	if ev.Change != nil {
		if err := checkChange(ev.Change); err != nil {
			return cat, "", err
		}
	}
	if ev.Issue != nil && (ev.Issue.IssueID == ([16]byte{}) || ev.Issue.Kind == "" || u.deps.IssueSink == nil) {
		return cat, "", bad("issue history row needs issue id, kind and a registered IssueSink")
	}
	return cat, vis, nil
}

func checkChange(c *ChangeSpec) error {
	if c.EntityType == "" || !actionSet[c.Action] {
		return bad("change_log needs an entity type and an action of create, update or remove")
	}
	for _, ch := range c.Channels {
		if !validChannel(ch) {
			return bad("unknown change_log channel")
		}
	}
	return nil
}
