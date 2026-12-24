package fieldcfg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestNoEngineFailsClosed(t *testing.T) {
	r := newRig(t, true)
	ent := &testkit.Entitlements{Keys: map[string]bool{"draft_publish": true}}
	dom, _ := fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: r.st, Defaults: okDefaults{}, Jobs: noJobs{}, Entitlements: ent})
	svc, _ := fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{Authz: r.az, Domain: dom, Entitlements: ent})
	if _, err := svc.PutCells(context.Background(), nil, actor, cells()); !errors.Is(err, fieldcfg.ErrNoEngine) {
		t.Fatal(err)
	}
	if _, err := svc.Publish(context.Background(), nil, actor, fieldcfg.PublishInput{}); !errors.Is(err, fieldcfg.ErrNoEngine) {
		t.Fatal(err)
	}
}

func TestPublishChecksVersionAndComment(t *testing.T) {
	r := newRig(t, true)
	r.st.draft = &fieldcfg.DraftInfo{ID: uuid.New(), Version: 5}
	if _, err := r.svc.Publish(context.Background(), nil, actor, fieldcfg.PublishInput{ExpectedDraftVersion: 4}); !errors.Is(err, config.ErrStaleVersion) {
		t.Fatal(err)
	}
	long := make([]rune, 501)
	for i := range long {
		long[i] = 'x'
	}
	if _, err := r.svc.Publish(context.Background(), nil, actor, fieldcfg.PublishInput{ExpectedDraftVersion: 5, Comment: string(long)}); err == nil {
		t.Fatal("long comment accepted")
	}
	if _, err := r.svc.Publish(context.Background(), nil, actor, fieldcfg.PublishInput{ExpectedDraftVersion: 5, Backfills: 1}); err == nil {
		t.Fatal("backfills accepted")
	}
	res, err := r.svc.Publish(context.Background(), nil, actor, fieldcfg.PublishInput{ExpectedDraftVersion: 5})
	if err != nil || res.Number != 9 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestPublishNeedsPlanEntitlement(t *testing.T) {
	r := newRig(t, false)
	r.st.draft = &fieldcfg.DraftInfo{ID: uuid.New(), Version: 1}
	if _, err := r.svc.Publish(context.Background(), nil, actor, fieldcfg.PublishInput{ExpectedDraftVersion: 1}); err == nil {
		t.Fatal("published without draft_publish")
	}
}

func TestRestoreNeedsBothAtomsAndTouchesNoIssue(t *testing.T) {
	r := newRig(t, true)
	r.st.draft = nil
	if _, err := r.svc.Restore(context.Background(), nil, actor, 0); err == nil {
		t.Fatal("version 0")
	}
	r.az.deny[fieldcfg.AtomConfigPublish] = true
	if _, err := r.svc.Restore(context.Background(), nil, actor, 2); err == nil {
		t.Fatal("restore without the publish atom")
	}
}

func TestMatrixReadAsksBothAtomsAfterReads(t *testing.T) {
	r := newRig(t, true)
	m, err := r.svc.GetMatrix(context.Background(), nil, actor, fieldcfg.ScopeRef{Scope: "workspace"}, "", "")
	if err != nil || m.FieldsEpoch != 7 || len(m.Rows) == 0 {
		t.Fatalf("%v", err)
	}
	if len(r.az.asked) != 2 || r.az.asked[0] != fieldcfg.AtomConfigRead || r.az.asked[1] != fieldcfg.AtomDefRead {
		t.Fatalf("%v", r.az.asked)
	}
	r.az.deny[fieldcfg.AtomDefRead] = true
	if _, err := r.svc.GetMatrix(context.Background(), nil, actor, fieldcfg.ScopeRef{Scope: "workspace"}, "", ""); err == nil {
		t.Fatal("matrix without field.definition.read")
	}
	r.az.deny = map[string]bool{}
	r.st.scopeOK = false
	if _, err := r.svc.GetMatrix(context.Background(), nil, actor, fieldcfg.ScopeRef{Scope: "team", Team: &teamA}, "", ""); err == nil {
		t.Fatal("foreign team scope answered")
	}
}

func TestReportCountsNewlyRequiredAndCaps(t *testing.T) {
	r := newRig(t, true)
	r.st.missing = 12
	doc := fieldcfg.Doc{V: 1, FieldConfigs: []fieldcfg.Row{{Field: "custom:env", RequiredMode: s("always")}}}
	dom, _ := fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: r.st, Defaults: okDefaults{}, Jobs: noJobs{}, Entitlements: &testkit.Entitlements{}})
	rep, err := dom.Report(context.Background(), nil, actor.WorkspaceID, doc)
	if err != nil || !rep.OK() || len(rep.Resolutions) != 1 || rep.Resolutions[0].Count != 12 || rep.Resolutions[0].Capped {
		t.Fatalf("%v %+v", err, rep)
	}
	r.st.missing = fieldcfg.CountCap
	rep, _ = dom.Report(context.Background(), nil, actor.WorkspaceID, doc)
	if !rep.Resolutions[0].Capped || rep.Resolutions[0].Count != fieldcfg.CountCap-1 {
		t.Fatalf("%+v", rep.Resolutions)
	}
	r.st.countErr = errors.New("boom")
	if _, err = dom.Report(context.Background(), nil, actor.WorkspaceID, doc); err == nil {
		t.Fatal("a failed count must fail the report, not pass it")
	}
}
