package jobs

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func types(l queue.Life, k Kind) (out []string) {
	for _, e := range lifeEvents(l, k) {
		out = append(out, e.Type)
	}
	return out
}

func TestLifeEventsOnlyWhenEventKind(t *testing.T) {
	loud, silent := Kind{EventKind: "bulk_batch"}, Kind{}
	id := uuid.New()
	cases := []struct {
		ev   string
		k    Kind
		want []string
	}{
		{"started", loud, []string{"job.started"}}, {"started", silent, nil},
		{"completed", loud, []string{"job.completed"}}, {"completed", silent, nil},
		{"dead", loud, []string{"job.failed", "system.dlq_message_received"}}, {"dead", silent, []string{"system.dlq_message_received"}},
		{"failed", loud, nil},
	}
	for _, c := range cases {
		got := types(queue.Life{Event: c.ev, ID: id}, c.k)
		if len(got) != len(c.want) {
			t.Errorf("%s/%q: %v, want %v", c.ev, c.k.EventKind, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v, want %v", c.ev, got, c.want)
			}
		}
	}
}
