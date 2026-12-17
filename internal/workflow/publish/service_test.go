package publish_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

type svcRig struct {
	svc *publish.Service
	eng *fakeEngine
	st  *fakeStore
	az  *fakeAuthz
}

func newSvcRig(t *testing.T, has bool, atoms ...string) *svcRig {
	t.Helper()
	st := newStore()
	eng := &fakeEngine{snap: map[int]json.RawMessage{}}
	az := holds(atoms...)
	svc, err := publish.New(az, eng, st, newDomain(t, st, &fakeSLA{}, &fakeRecompute{}, has), fakeLive{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &svcRig{svc, eng, st, az}
}

func TestNewRequiresAuthorizerAndEngine(t *testing.T) {
	st := newStore()
	d := newDomain(t, st, &fakeSLA{}, &fakeRecompute{}, true)
	cases := map[string]func() error{
		"authz":  func() error { _, e := publish.New(nil, &fakeEngine{}, st, d, fakeLive{}, nil); return e },
		"engine": func() error { _, e := publish.New(holds(), nil, st, d, fakeLive{}, nil); return e },
		"store":  func() error { _, e := publish.New(holds(), &fakeEngine{}, nil, d, fakeLive{}, nil); return e },
		"domain": func() error { _, e := publish.New(holds(), &fakeEngine{}, st, nil, fakeLive{}, nil); return e },
		"live":   func() error { _, e := publish.New(holds(), &fakeEngine{}, st, d, nil, nil); return e },
	}
	for name, f := range cases {
		if err := f(); !errors.Is(err, publish.ErrBadDeps) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func openDraft(r *svcRig, version int) {
	r.st.latest, r.st.hasDraf = publish.DraftRef{ID: id(50), Version: version, Status: "open"}, true
}

func TestPublishNeedsAtomAndCallsEngineOnce(t *testing.T) {
	r := newSvcRig(t, true)
	openDraft(r, 4)
	_, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 4})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeForbidden || len(r.eng.published) != 0 {
		t.Fatalf("without workflow.publish: %v", err)
	}
	r = newSvcRig(t, true, "workflow.publish")
	openDraft(r, 4)
	res, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 4, Comment: "go"})
	if err != nil || res.Number != 3 || res.Outcome != config.OutcomePublished || len(r.eng.published) != 1 || r.eng.published[0] != id(50) {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestPublishStaleExpectedVersionIs409(t *testing.T) {
	r := newSvcRig(t, true, "workflow.publish")
	openDraft(r, 4)
	_, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 3})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeConflict || len(r.eng.published) != 0 {
		t.Fatalf("%v", err)
	}
}

// Replay: the call that already published returns the same version; nothing is applied twice.
func TestPublishReplayReturnsSameVersion(t *testing.T) {
	r := newSvcRig(t, true, "workflow.publish")
	r.st.latest, r.st.hasDraf = publish.DraftRef{ID: id(50), Version: 5, Status: "published", VersionID: id(70), Number: 9}, true
	res, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 4})
	if err != nil || !res.Replayed || res.Number != 9 || res.VersionID != id(70) || len(r.eng.published) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 2}); err == nil {
		t.Fatal("an older expected version on a published draft is stale, not a replay")
	}
}

func TestPublishOutcomesAreAnswers(t *testing.T) {
	r := newSvcRig(t, true, "workflow.publish")
	openDraft(r, 1)
	r.eng.outcome = config.OutcomeConflicted
	res, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 1})
	if err != nil || res.Outcome != config.OutcomeConflicted {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestPublishErrors(t *testing.T) {
	r := newSvcRig(t, true, "workflow.publish")
	if _, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 1}); err == nil {
		t.Fatal("no draft is 404")
	}
	openDraft(r, 1)
	if _, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 1, Comment: strings.Repeat("x", 501)}); err == nil {
		t.Fatal("comment over 500 runes")
	}
	r.st.info.Found = false
	if _, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 1}); err == nil {
		t.Fatal("a foreign or unknown workflow is 404")
	}
	r = newSvcRig(t, false, "workflow.publish")
	openDraft(r, 1)
	if _, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 1}); err == nil || len(r.eng.published) != 0 {
		t.Fatal("below draft_publish the publish call is refused")
	}
	boom := errors.New("boom")
	r = newSvcRig(t, true, "workflow.publish")
	openDraft(r, 1)
	r.eng.err = boom
	if _, err := r.svc.Publish(txCtx(), nil, publish.PublishInput{WorkflowID: id(1), ExpectedDraftVersion: 1}); !errors.Is(err, boom) {
		t.Fatalf("engine errors pass through so the caller rolls back: %v", err)
	}
}
