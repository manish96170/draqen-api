package queue

import (
	"testing"

	"github.com/google/uuid"
)

func eventTypes(l Life, eventKind string) (out []string) {
	for _, e := range lifeEvents(l, eventKind) {
		out = append(out, e.Type)
	}
	return out
}

func TestLifeEventsOnlyWhenEventKind(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		ev, kind string
		want     []string
	}{
		{"started", "bulk_batch", []string{"job.started"}}, {"started", "", nil},
		{"completed", "bulk_batch", []string{"job.completed"}}, {"completed", "", nil},
		{"dead", "bulk_batch", []string{"job.failed", "system.dlq_message_received"}}, {"dead", "", []string{"system.dlq_message_received"}},
		{"failed", "bulk_batch", nil}, {"deferred", "bulk_batch", nil}, {"deferred", "", nil},
	}
	for _, c := range cases {
		got := eventTypes(Life{Event: c.ev, ID: id}, c.kind)
		if len(got) != len(c.want) {
			t.Errorf("%s/%q: %v, want %v", c.ev, c.kind, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v, want %v", c.ev, got, c.want)
			}
		}
	}
}
