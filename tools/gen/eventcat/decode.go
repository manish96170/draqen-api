package main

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
	consumerRe  = regexp.MustCompile(`\b(AU|RT|AN|SY|SLA|IX|RU|PS|CI|VM|VZ|SIEM)\b(?: \(([^)]*)\))?`)
)

var optional = []string{"notify_rule", "consumers_other"}

func decodeVisibility(raw string) (vis, profile, note string, ok bool) {
	if m := visInternal.FindStringSubmatch(raw); m != nil {
		return "internal", "", m[1], true
	}
	if m := visCustomer.FindStringSubmatch(raw); m != nil {
		return "customer", m[1], m[2], true
	}
	return "", "", "", false
}

func jsonString(f field) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader([]byte(f.raw)))
	var s *string
	if err := dec.Decode(&s); err != nil || dec.More() || s == nil {
		return "", false
	}
	return *s, true
}

func decode(file string, recs []record) ([]Event, error) {
	seen := map[string]int{}
	out := make([]Event, 0, len(recs))
	for _, r := range recs {
		vals := map[string]string{}
		for _, k := range append(append([]string{}, required...), optional...) {
			f, ok := r.fields[k]
			if !ok {
				if k == "notify_rule" || k == "consumers_other" {
					continue
				}
				return nil, &parseError{file, r.line, "event record is missing column " + k}
			}
			s, ok := jsonString(f)
			if !ok && k != "updated_from" {
				return nil, &parseError{file, f.line, "column " + k + " is not a JSON string"}
			}
			vals[k] = s
		}
		t := vals["type"]
		if t == "" {
			return nil, &parseError{file, r.line, "empty event type"}
		}
		if first, dup := seen[t]; dup {
			return nil, &parseError{file, r.line, fmt.Sprintf("duplicate event %q (first at line %d)", t, first)}
		}
		seen[t] = r.line
		e := Event{Type: t, Section: vals["section"], Emitter: vals["emitter"], Webhook: vals["webhook"],
			NotifyRule: vals["notify_rule"], Idempotency: vals["idempotency"], Ordering: vals["ordering"], Store: vals["store"]}
		var ok bool
		if e.Visibility, e.Profile, e.VisNote, ok = decodeVisibility(vals["visibility"]); !ok {
			return nil, &parseError{file, r.fields["visibility"].line, "column visibility has unknown value " + vals["visibility"]}
		}
		routing(&e, vals["consumers_other"])
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out, nil
}
