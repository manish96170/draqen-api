package customers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func cid(n string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("cnt/"+n)) }

func envOf(typ string, payload any, scope uuid.UUID) events.Envelope {
	raw, _ := json.Marshal(payload)
	e := events.Envelope{ID: cid("ev/" + typ), Type: typ, WorkspaceID: cid("ws"), Payload: raw, Entity: events.EntityRef{Type: "issue", ID: cid("issue")}}
	e.Meta.Scope.CustomerID = scope
	return e
}

type fakeEnq struct {
	jobs []string
	err  error
}

func (f *fakeEnq) Enqueue(_ context.Context, ws, c uuid.UUID, trigger string) error {
	f.jobs = append(f.jobs, c.String()+"|"+trigger)
	return f.err
}

type fakeLookup struct {
	m     map[uuid.UUID]uuid.UUID
	asked []uuid.UUID
}

func (f *fakeLookup) CustomersOfIssues(_ context.Context, _ uuid.UUID, is []uuid.UUID) ([]uuid.UUID, error) {
	f.asked = append(f.asked, is...)
	var out []uuid.UUID
	for _, i := range is {
		if c, ok := f.m[i]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func TestExtractCustomerChangedIgnoresNullsAndDuplicates(t *testing.T) {
	a, b := cid("a"), cid("b")
	for name, c := range map[string]struct {
		p     map[string]any
		scope uuid.UUID
		want  []uuid.UUID
	}{
		"both":      {map[string]any{"from_customer_id": a, "to_customer_id": b}, uuid.Nil, []uuid.UUID{a, b}},
		"from null": {map[string]any{"from_customer_id": nil, "to_customer_id": b}, uuid.Nil, []uuid.UUID{b}},
		"to null":   {map[string]any{"from_customer_id": a, "to_customer_id": nil}, uuid.Nil, []uuid.UUID{a}},
		"same":      {map[string]any{"from_customer_id": a, "to_customer_id": a}, a, []uuid.UUID{a}},
		"both null": {map[string]any{}, uuid.Nil, nil},
	} {
		tc, ok, err := Extract(envOf("issue.customer_changed", c.p, c.scope))
		if err != nil || !ok || !slices.Equal(tc.Customers, c.want) {
			t.Errorf("%s: %v %v %v", name, tc.Customers, ok, err)
		}
	}
}

func TestExtractIssueCreatedUsesTheSnapshotCreationTime(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tc, ok, err := Extract(envOf("issue.created", map[string]any{"issue": map[string]any{"customer_id": cid("a"), "created_at": at}}, uuid.Nil))
	if err != nil || !ok || tc.Activity == nil || !tc.Activity.Equal(at) || !slices.Equal(tc.Customers, []uuid.UUID{cid("a")}) {
		t.Fatalf("%+v %v %v", tc, ok, err)
	}
	tc, _, _ = Extract(envOf("issue.created", map[string]any{"issue": map[string]any{"customer_id": nil, "created_at": at}}, uuid.Nil))
	if len(tc.Customers) != 0 || tc.Activity != nil {
		t.Fatalf("issue without customer: %+v", tc)
	}
}

func TestExtractMergedAndMovedNeedTheLookup(t *testing.T) {
	tc, _, _ := Extract(envOf("issue.merged", map[string]any{"source_issue_id": cid("s"), "target_issue_id": cid("t")}, uuid.Nil))
	if !slices.Equal(tc.Issues, []uuid.UUID{cid("s"), cid("t")}) || len(tc.Customers) != 0 {
		t.Fatalf("%+v", tc)
	}
	tc, _, _ = Extract(envOf("issue.moved", map[string]any{"from_team_id": cid("x"), "to_team_id": cid("y")}, uuid.Nil))
	if !slices.Equal(tc.Issues, []uuid.UUID{cid("issue")}) {
		t.Fatalf("moved: %+v", tc)
	}
	tc, _, _ = Extract(envOf("issue.moved", map[string]any{}, cid("sc")))
	if !slices.Equal(tc.Customers, []uuid.UUID{cid("sc")}) || len(tc.Issues) != 0 {
		t.Fatalf("moved with scope: %+v", tc)
	}
}

func TestExtractSLAEventsAndBreachedHealth(t *testing.T) {
	for _, typ := range []string{"issue_sla.breached", "issue_sla.met", "issue_sla.stopped", "issue_sla.set"} {
		tc, ok, _ := Extract(envOf(typ, map[string]any{}, cid("sc")))
		if !ok || !slices.Equal(tc.Customers, []uuid.UUID{cid("sc")}) || tc.Health != (typ == "issue_sla.breached") {
			t.Errorf("%s: %+v", typ, tc)
		}
	}
	e := envOf("issue_sla.met", map[string]any{}, uuid.Nil)
	e.Entity = events.EntityRef{Type: "issue_sla", ID: cid("sla")}
	e.Meta.Scope.IssueID = cid("scopeissue")
	if tc, _, _ := Extract(e); !slices.Equal(tc.Issues, []uuid.UUID{cid("scopeissue")}) {
		t.Fatalf("scope issue: %+v", tc)
	}
}

func TestExtractCommentOnlyExternalOnIssues(t *testing.T) {
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	mk := func(target, vis string) events.Envelope {
		return envOf("comment.created", map[string]any{"comment": map[string]any{"target_type": target, "visibility": vis, "issue_id": cid("issue"), "created_at": at}}, cid("sc"))
	}
	if tc, ok, _ := Extract(mk("issue", "external")); !ok || tc.Activity == nil || !tc.Activity.Equal(at) || len(tc.Customers) != 1 {
		t.Fatalf("external issue comment: %+v %v", tc, ok)
	}
	for _, c := range [][2]string{{"issue", "internal"}, {"document", "external"}, {"customer_note", "external"}} {
		if _, ok, _ := Extract(mk(c[0], c[1])); ok {
			t.Errorf("%v must be ignored", c)
		}
	}
}

func TestExtractIgnoresOtherTypesAndRejectsBadPayload(t *testing.T) {
	if _, ok, err := Extract(envOf("issue.updated", map[string]any{}, cid("a"))); ok || err != nil {
		t.Fatal("issue.updated is not consumed")
	}
	e := envOf("issue.created", nil, uuid.Nil)
	e.Payload = []byte("{")
	if _, _, err := Extract(e); err == nil {
		t.Fatal("bad payload")
	}
	c := &CountersConsumer{Refresh: &fakeEnq{}}
	if err := c.Handle(context.Background(), e); !errors.Is(err, events.ErrPermanent) {
		t.Fatalf("bad payload is permanent: %v", err)
	}
}
