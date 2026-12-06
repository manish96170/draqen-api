package events

import (
	"errors"
	"sort"
)

// ErrNoRoute: a topic of an outbox row is not a queue of events.md 5.1. The relay refuses the whole event (it is retried with back-off and the
// lag alert fires), so a typo or a half-deployed catalogue never drops an event silently.
var ErrNoRoute = errors.New("events: topic has no route")

// Route is the destination of one topic. Grouped means the outbox ordering key becomes the group key of the message (serial per key); the
// other queues take no ordering (events.md 5.1, last column).
type Route struct {
	Queue   string
	Grouped bool
}

// routes is the static table of events.md 5.1 (the generated catalogue names the topics, see tools/gen/internal/vocab/route.go). The FIFO
// topic of the SIEM stream is the bare queue name in Postgres mode; the SQS adapter (U15) adds the suffix itself.
var routes = map[string]Route{
	"events-webhooks":        {"events-webhooks", false},
	"events-notifications":   {"events-notifications", true},
	"notify-email":           {"notify-email", false},
	"notify-slack":           {"notify-slack", false},
	"notify-teams":           {"notify-teams", false},
	"notify-push":            {"notify-push", false},
	"events-rules":           {"events-rules", true},
	"events-sla":             {"events-sla", true},
	"events-analytics":       {"events-analytics", false},
	"events-sync":            {"events-sync", true},
	"events-index":           {"events-index", false},
	"events-rollups":         {"events-rollups", true},
	"events-views":           {"events-views", false},
	"events-publish":         {"events-publish", true},
	"events-config":          {"events-config", false},
	"events-audit-siem.fifo": {"events-audit-siem", true},
}

// RouteOf returns the route of a topic, or ErrNoRoute.
func RouteOf(topic string) (Route, error) {
	r, ok := routes[topic]
	if !ok {
		return Route{}, ErrNoRoute
	}
	return r, nil
}

// Topics lists every routed topic, sorted.
func Topics() []string {
	out := make([]string, 0, len(routes))
	for t := range routes {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func knownQueue(q string) bool {
	for _, r := range routes {
		if r.Queue == q {
			return true
		}
	}
	return false
}

// topicsOf lists the topics that route to queue: the catch-up filters outbox rows on them in SQL, before its page limit.
func topicsOf(queue string) []string {
	var out []string
	for t, r := range routes {
		if r.Queue == queue {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}
