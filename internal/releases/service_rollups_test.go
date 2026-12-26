package releases

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func rid(s string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(s)) }

func rollEnv(typ string, payload map[string]any, from map[string]any) events.Envelope {
	raw, _ := json.Marshal(payload)
	e := events.Envelope{ID: rid("ev" + typ), Type: typ, WorkspaceID: rid("ws"), Payload: raw, Entity: events.EntityRef{Type: "issue", ID: rid("is")}}
	if from != nil {
		e.Meta.UpdatedFrom, _ = json.Marshal(from)
	}
	return e
}

func TestExtractMapsEachTopicToIssueAndBothFixVersionSets(t *testing.T) {
	old, now := rid("old"), rid("new")
	e := rollEnv("issue.updated", map[string]any{"issue": map[string]any{"id": rid("is"), "fix_version_ids": []uuid.UUID{now}}}, map[string]any{"fix_version_ids": []uuid.UUID{old}})
	tc, ok, err := Extract(e)
	if err != nil || !ok || !slices.Equal(tc.Issues, []uuid.UUID{rid("is")}) || !slices.Equal(tc.Versions, []uuid.UUID{now, old}) {
		t.Fatalf("%+v %v %v", tc, ok, err)
	}
	for _, typ := range []string{"issue.created", "issue.deleted", "issue.status_changed", "issue.security_level_changed", "issue.restored", "issue.completed", "issue.canceled", "issue.reopened"} {
		tc, ok, err := Extract(rollEnv(typ, map[string]any{}, nil))
		if err != nil || !ok || len(tc.Issues) != 1 {
			t.Errorf("%s: %+v %v %v", typ, tc, ok, err)
		}
	}
	m, _, _ := Extract(rollEnv("issue.merged", map[string]any{"source_issue_id": rid("s"), "target_issue_id": rid("t")}, nil))
	if len(m.Issues) != 3 {
		t.Errorf("merged: %v", m.Issues)
	}
	if _, ok, _ := Extract(rollEnv("issue.title_changed", nil, nil)); ok {
		t.Error("an unrelated topic is ignored")
	}
	if _, ok, err := Extract(events.Envelope{Type: "issue.updated", Payload: []byte("{")}); ok || err == nil {
		t.Error("an unreadable payload is an error")
	}
}

func TestExtractBoundsAndIgnoresMalformedIDLists(t *testing.T) {
	many := make([]uuid.UUID, 1000)
	for i := range many {
		many[i] = rid(string(rune('a'+i%26)) + string(rune(i)))
	}
	tc, _, _ := Extract(rollEnv("issue.updated", map[string]any{"issue": map[string]any{"fix_version_ids": many}}, nil))
	if len(tc.Versions) > maxRollupIDs {
		t.Fatalf("%d", len(tc.Versions))
	}
	tc, ok, err := Extract(rollEnv("issue.updated", map[string]any{"issue": map[string]any{"fix_version_ids": "x"}}, map[string]any{"fix_version_ids": []int{1}}))
	if err != nil || !ok || len(tc.Versions) != 0 {
		t.Fatalf("%+v %v %v", tc, ok, err)
	}
}

type fakeRollup struct {
	found     []uuid.UUID
	recompute []uuid.UUID
	asked     struct{ hints, issues []uuid.UUID }
	err       error
}

func (f *fakeRollup) VersionsOf(_ context.Context, _ db.Querier, _ uuid.UUID, h, i []uuid.UUID, _ int) ([]uuid.UUID, error) {
	f.asked.hints, f.asked.issues = h, i
	return f.found, f.err
}
func (f *fakeRollup) Recompute(_ context.Context, _ db.Querier, _, v uuid.UUID) (bool, error) {
	f.recompute = append(f.recompute, v)
	return true, f.err
}
func (f *fakeRollup) Page(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]uuid.UUID, error) {
	return nil, nil
}

type fakeEnq struct {
	ws       uuid.UUID
	versions []uuid.UUID
	trigger  string
}

func (f *fakeEnq) Enqueue(_ context.Context, ws uuid.UUID, v []uuid.UUID, trig string) error {
	f.ws, f.versions, f.trigger = ws, v, trig
	return nil
}

func inTx(t *testing.T) context.Context {
	t.Helper()
	return db.WithTxInfo(context.Background(), db.TxInfo{Q: &testkit.Tx{}})
}

func TestConsumerRecomputesResolvedVersionsInWorkspaceOnly(t *testing.T) {
	a, b := rid("a"), rid("b")
	f := &fakeRollup{found: []uuid.UUID{a, b}}
	c := &RollupConsumer{Store: f}
	e := rollEnv("issue.updated", map[string]any{"issue": map[string]any{"id": rid("is")}}, nil)
	if err := c.Handle(inTx(t), e); err != nil || !slices.Equal(f.recompute, []uuid.UUID{a, b}) {
		t.Fatal(err, f.recompute)
	}
	if err := c.Handle(inTx(t), rollEnv("issue.title_changed", nil, nil)); err != nil || len(f.recompute) != 2 {
		t.Fatal("unrelated event must do nothing")
	}
}

func TestConsumerStagesOneJobKeyedByEventWhenWired(t *testing.T) {
	f, q := &fakeRollup{found: []uuid.UUID{rid("a")}}, &fakeEnq{}
	c := &RollupConsumer{Store: f, Enqueue: q}
	e := rollEnv("issue.created", map[string]any{}, nil)
	if err := c.Handle(inTx(t), e); err != nil || q.trigger != e.ID.String() || q.ws != e.WorkspaceID || len(f.recompute) != 0 {
		t.Fatal(err, q)
	}
	o := RollupJobOpts(e.WorkspaceID, q.trigger)
	if o.DedupeKey != RollupKind+":"+e.WorkspaceID.String()+":"+e.ID.String() || o.GroupKey != RollupKind+":"+e.WorkspaceID.String() {
		t.Fatalf("%+v", o)
	}
}

func TestConsumerCapsFanOutAndFailsClosed(t *testing.T) {
	var many []uuid.UUID
	for i := 0; i < MaxRollupVersions+1; i++ {
		many = append(many, rid(string(rune(i+100))))
	}
	f := &fakeRollup{found: many}
	if err := (&RollupConsumer{Store: f}).Handle(inTx(t), rollEnv("issue.created", map[string]any{}, nil)); err != nil || len(f.recompute) != MaxRollupVersions {
		t.Fatal(err, len(f.recompute))
	}
	c := &RollupConsumer{Store: f}
	if err := c.Handle(context.Background(), rollEnv("issue.created", map[string]any{}, nil)); !errors.Is(err, ErrBadRollup) {
		t.Fatal("no transaction must fail closed", err)
	}
	e := rollEnv("issue.created", map[string]any{}, nil)
	e.WorkspaceID = uuid.Nil
	if err := c.Handle(inTx(t), e); !errors.Is(err, ErrBadRollup) {
		t.Fatal(err)
	}
	if err := c.Handle(inTx(t), events.Envelope{Type: "issue.updated", Payload: []byte("{")}); !errors.Is(err, events.ErrPermanent) {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := (&RollupConsumer{Store: &fakeRollup{err: boom}}).Handle(inTx(t), rollEnv("issue.created", map[string]any{}, nil)); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}
