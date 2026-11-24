//go:build eventcat

package events

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
)

// Every topic the generated catalogue can put in an outbox row has a route, so the relay never stalls on an unknown topic.
func TestEveryCatalogueTopicIsRouted(t *testing.T) {
	topics := map[string]int{}
	for _, row := range eventcat.All {
		for _, topic := range row.Topics {
			if _, err := RouteOf(topic); err != nil {
				t.Fatalf("%s: topic %q has no route", row.Type, topic)
			}
			topics[topic]++
		}
	}
	if len(topics) < 10 {
		t.Fatalf("only %d distinct topics seen: the catalogue is not the generated one", len(topics))
	}
	t.Logf("%d events, %d distinct topics, all routed", len(eventcat.All), len(topics))
}
