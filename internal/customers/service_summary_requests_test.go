package customers

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// summaryStore stands in for the SQL: Get returns one customer, Summary reports the flag it was given and fills the request counters only when it is set.
type summaryStore struct {
	Store
	cust Customer
	got  *bool
}

func (s summaryStore) Get(context.Context, db.Querier, visibility.Composer, reqctx.Actor, string) (Customer, error) {
	return s.cust, nil
}

func (s summaryStore) Summary(_ context.Context, _ db.Querier, _ visibility.Composer, _ reqctx.Actor, _, _ uuid.UUID, requests bool) (Summary, error) {
	*s.got = requests
	var out Summary
	if requests {
		n := 4
		out.OpenRequests, out.LinkedIssueCount = &n, &n
	}
	return out, nil
}

func summaryRun(t *testing.T, deny ...string) (Summary, bool) {
	t.Helper()
	ws, user := uuid.New(), uuid.New()
	actor := reqctx.Actor{WorkspaceID: ws, UserID: user, ActorID: user, MemberType: "internal", ActorType: "user"}
	az := &testkit.Authorizer{}
	az.DenyAtoms(deny...)
	var got bool
	s := &Service{db: &testkit.DB{As: actor}, authz: az, store: summaryStore{cust: Customer{ID: uuid.New(), WorkspaceID: ws}, got: &got}}
	out, err := s.Summary(context.Background(), actor, "acme")
	if err != nil {
		t.Fatal(err)
	}
	return out, got
}

func TestSummaryRequestCountersNeedRequestRead(t *testing.T) {
	out, may := summaryRun(t, AtomRequestRead)
	raw, _ := json.Marshal(out)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	if may || out.OpenRequests != nil || out.LinkedIssueCount != nil {
		t.Fatalf("without customer_request.read: requests=%v %+v", may, out)
	}
	for _, k := range []string{"open_requests", "linked_issue_count"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s must be absent without customer_request.read", k)
		}
	}
}

func TestSummaryRequestCountersWithRequestRead(t *testing.T) {
	out, may := summaryRun(t)
	if !may || out.OpenRequests == nil || *out.OpenRequests != 4 || out.LinkedIssueCount == nil {
		t.Fatalf("with customer_request.read: requests=%v %+v", may, out)
	}
}
