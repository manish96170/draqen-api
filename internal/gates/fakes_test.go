package gates_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

type fakeLoader struct{ exact, wild *gates.EdgeGates }

func (f fakeLoader) Load(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID, uuid.UUID) (*gates.EdgeGates, *gates.EdgeGates, error) {
	return f.exact, f.wild, nil
}

// fakeMatcher matches when the filter text is "true".
type fakeMatcher struct{}

func (fakeMatcher) Match(_ context.Context, f json.RawMessage, _ any) (bool, error) {
	return string(f) == "true", nil
}

type fakePolicy struct{ override, bypass bool }

func (p fakePolicy) CanOverride(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (bool, error) {
	return p.override, nil
}

func (p fakePolicy) CanBypass(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (uuid.UUID, bool, error) {
	return id("grant"), p.bypass, nil
}

type fakeLinks struct {
	merged []gates.GitLinkRef
	open   int
	links  []gates.GitLinkRef // open links by kind and provider; when set it replaces open
}

func (f fakeLinks) MergedPRs(context.Context, uuid.UUID, uuid.UUID, []string) ([]gates.GitLinkRef, error) {
	return f.merged, nil
}

func (f fakeLinks) OpenPRCount(_ context.Context, _, _ uuid.UUID, kinds, providers []string) (int, error) {
	if f.links == nil {
		return f.open, nil
	}
	n := 0
	for _, l := range f.links {
		if l.State == "open" && (len(kinds) == 0 || slices.Contains(kinds, l.Kind)) && (len(providers) == 0 || slices.Contains(providers, l.Provider)) {
			n++
		}
	}
	return n, nil
}

// fakeValues treats a field as empty when it is absent from set or set to "".
type fakeValues struct{ set map[string]string }

func (f fakeValues) Empty(_ context.Context, _ any, field string) (bool, error) {
	if field == "unknown" {
		return false, errors.New("unknown field")
	}
	return f.set[field] == "", nil
}

type fakeReqs struct{ miss []gates.Missing }

func (f fakeReqs) Missing(context.Context, db.Querier, *gates.Change) ([]gates.Missing, error) {
	return f.miss, nil
}

type fakeComments struct {
	rc    *gates.RecentComment
	asked uuid.UUID
	since time.Time
}

func (f *fakeComments) Recent(_ context.Context, _ db.Querier, _, _, user uuid.UUID, _ string, since time.Time) (*gates.RecentComment, error) {
	f.asked, f.since = user, since
	return f.rc, nil
}

func gate(tag, typ, cfg string, pos int) gates.Gate {
	return gates.Gate{ID: id(tag), Type: typ, Config: json.RawMessage(cfg), SchemaVersion: 1, Position: pos, Enabled: true}
}

func edge(gs ...gates.Gate) *gates.EdgeGates { return &gates.EdgeGates{Enabled: true, Gates: gs} }

func change() *gates.Change {
	from := id("from")
	return &gates.Change{
		Workspace: id("ws"), TeamID: id("team"), IssueID: id("issue"), WorkflowID: id("wf"), From: &from, To: id("to"), Via: "ui",
		Actor: reqctx.Actor{WorkspaceID: id("ws"), UserID: id("user"), ActorID: id("user"), ActorType: "user"},
	}
}

func evaluator(l fakeLoader, p fakePolicy, d gates.Deps) *gates.Service {
	s, err := gates.NewEvaluator(gates.Launch(d), l, fakeMatcher{}, p)
	if err != nil {
		panic(err)
	}
	return s
}
