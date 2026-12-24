package customers

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestRebaseResumesAfterAFailedBatch(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 12)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	f.FailAfter = 2
	j := rebaseJob(t, f, 5)
	if err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase}); err == nil {
		t.Fatal("the failure must surface so the queue retries")
	}
	done := 0
	for _, c := range f.live() {
		done += c.Touched
	}
	if done != 5 {
		t.Fatalf("the first batch committed alone: %d", done)
	}
	f.FailAfter = 0
	if err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase}); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.live() {
		if c.Touched != 1 {
			t.Fatalf("customer %s written %d times", c.ID, c.Touched)
		}
	}
}
