package vocab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

// Event is one catalogue event. Visibility is the runtime value (internal or
// customer); Profile and VisNote carry the projection profile and condition.
type Event struct {
	Type, Section, Emitter       string
	Visibility, Profile, VisNote string
	Webhook, NotifyRule          string
	Idempotency, Ordering, Store string
	Consumers                    []string
	Audit                        bool
	AuditNote                    string
	Topics                       []string
}

var (
	visInternal = regexp.MustCompile(`^I(?: \((.*)\))?$`)
	visCustomer = regexp.MustCompile(`^C:(P-[A-Z0-9-]+)(?: \((.*)\))?$`)
)

var eventRequired = []string{"type", "section", "emitter", "visibility", "webhook", "idempotency", "ordering", "store"}

var eventSpec = Spec{
	Inline: []string{"catalog_version"}, Blocks: []string{"events"}, Required: []string{"events"}, Records: "events", KeyCol: "type",
	Columns: set("type", "section", "emitter", "emitter_inferred", "trigger", "payload", "updated_from", "visibility", "webhook",
		"notify_rule", "consumers_other", "idempotency", "ordering", "store", "retention", "enum_extensions", "sources"),
}

func set(k ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range k {
		m[s] = true
	}
	return m
}

// DecodeVisibility splits a visibility cell into runtime value, profile and note.
func DecodeVisibility(raw string) (vis, profile, note string, ok bool) {
	if m := visInternal.FindStringSubmatch(raw); m != nil {
		return "internal", "", m[1], true
	}
	if m := visCustomer.FindStringSubmatch(raw); m != nil {
		return "customer", m[1], m[2], true
	}
	return "", "", "", false
}

func jsonString(f Field) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader([]byte(f.Raw)))
	var s *string
	if err := dec.Decode(&s); err != nil || dec.More() || s == nil {
		return "", false
	}
	return *s, true
}

// ParseEvents reads the `events:` list of events.merged.yaml, sorted by type.
func ParseEvents(file string, src []byte) ([]Event, error) {
	sc, err := Scan(file, src, eventSpec)
	if err != nil {
		return nil, err
	}
	if len(sc.Records) == 0 {
		return nil, &ParseError{file, 1, "events: section has no records"}
	}
	seen := map[string]int{}
	out := make([]Event, 0, len(sc.Records))
	for _, r := range sc.Records {
		e, err := decodeEvent(file, r)
		if err != nil {
			return nil, err
		}
		if first, dup := seen[e.Type]; dup {
			return nil, &ParseError{file, r.Line, fmt.Sprintf("duplicate event %q (first at line %d)", e.Type, first)}
		}
		seen[e.Type] = r.Line
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out, nil
}
