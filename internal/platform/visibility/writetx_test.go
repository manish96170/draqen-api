package visibility

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// F00-U66 B01: a transaction that can write may hold uncommitted access changes; its actor context is never memoised and never answered from the memo.
func TestWriteTransactionNeverUsesTheSharedMemo(t *testing.T) {
	w := newWorld(archetypes())
	c, _ := newTestComposer(t, w, "org")
	q, a := &fakeQ{teams: baseTeams()}, arche("developer")
	composeAt(t, c, a, q, epA) // a committed, read-only transaction fills the memo
	write := func() {
		ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsID, User: usr(a.n), Epochs: epA, Q: q, Writes: true})
		if _, err := c.Compose(ctx, q, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List}); err != nil {
			t.Fatal(err)
		}
	}
	write()
	write()
	if loads(c) != 3 {
		t.Fatalf("each write transaction must load its own context: %d loads", loads(c))
	}
	composeAt(t, c, a, q, epA)
	if loads(c) != 3 {
		t.Fatalf("a write transaction filled the shared memo: %d loads", loads(c))
	}
}
