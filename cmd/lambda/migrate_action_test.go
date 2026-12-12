package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

type actionBackend struct {
	calls []string
	err   error
}

func (b *actionBackend) rec(s string) { b.calls = append(b.calls, s) }
func (b *actionBackend) Up(_ context.Context, _ string, c bool) ([]migrate.Record, error) {
	b.rec("up")
	if c {
		b.rec("contract")
	}
	return nil, b.err
}
func (b *actionBackend) Status(context.Context) ([]migrate.StatusRow, error) {
	b.rec("status")
	return nil, b.err
}
func (b *actionBackend) CheckContract(context.Context, string) (migrate.ContractReport, error) {
	b.rec("check-contract")
	return migrate.ContractReport{Allowed: true, Files: []migrate.ContractFile{}}, b.err
}
func (b *actionBackend) Bootstrap(context.Context) error { b.rec("bootstrap"); return b.err }
func (b *actionBackend) Roles(context.Context) error     { b.rec("roles"); return b.err }

func serveActions(t *testing.T, f *fakeRun, b migrate.Backend, events ...string) []string {
	t.Helper()
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := bootest.NewRuntime(t, cancel, events...)
	if code := serveMigrateProfile(ctx, migrateInputs(rt.Addr(), &out), rt.Client(), f.run, b); code != 0 {
		t.Fatalf("code %d", code)
	}
	return rt.Posted()
}

func TestMigrateProfileServesTheFiveActions(t *testing.T) {
	b := &actionBackend{}
	f := &fakeRun{}
	posted := serveActions(t, f, b,
		`{"action":"up"}`, `{"action":"status"}`, `{"action":"check-contract"}`, `{"action":"bootstrap"}`, `{"action":"roles"}`, `{"action":"up","allow_contract":true}`)
	if len(posted) != 6 || len(f.got) != 0 {
		t.Fatalf("%q runs=%d", posted, len(f.got))
	}
	for i, p := range posted {
		if strings.HasPrefix(p, "error") {
			t.Errorf("event %d failed: %q", i, p)
		}
	}
	if got := strings.Join(b.calls, ","); got != "up,status,check-contract,bootstrap,roles,up,contract" {
		t.Fatalf("%s", got)
	}
}

func TestMigrateProfileRefusesBadActionEventsWithoutTouchingAnything(t *testing.T) {
	b := &actionBackend{}
	f := &fakeRun{}
	posted := serveActions(t, f, b,
		`{"action":"down"}`, `{"action":""}`, `{"action":"up","RequestType":"Create"}`, `{"action":"up","tick":"tick-partitions-create"}`,
		`{"action":"up","target":3}`, `{"action":"status","allow_contract":true}`, `{"action":["up"]}`, `{"action":"up","extra":true}`)
	if len(posted) != 8 || len(b.calls) != 0 || len(f.got) != 0 {
		t.Fatalf("%q calls=%v runs=%d", posted, b.calls, len(f.got))
	}
	for _, p := range posted {
		if !strings.HasPrefix(p, "error") || !strings.Contains(p, "bad_event") {
			t.Errorf("not refused as bad_event: %q", p)
		}
	}
}

func TestMigrateProfileActionFailureCarriesFixedTextOnly(t *testing.T) {
	b := &actionBackend{err: errors.New("password=hunter2 host=db.internal")}
	posted := serveActions(t, &fakeRun{}, b, `{"action":"up"}`, `{"action":"roles"}`)
	for _, p := range posted {
		if !strings.HasPrefix(p, "error") || strings.Contains(p, "hunter2") || strings.Contains(p, "db.internal") {
			t.Errorf("%q", p)
		}
	}
	locked := &actionBackend{err: migrate.NewActionError(migrate.CodeLocked, "another migration run holds the lock; try again later")}
	posted = serveActions(t, &fakeRun{}, locked, `{"action":"up"}`)
	if !strings.Contains(posted[0], migrate.CodeLocked) {
		t.Fatalf("%q", posted)
	}
}

func TestMigrateProfileCustomResourceAndTickPathsAreUnchangedBesideActions(t *testing.T) {
	b := &actionBackend{}
	f := &fakeRun{}
	posted := serveActions(t, f, b,
		`{"RequestType":"Create","ResourceProperties":{"Contract":"false"}}`,
		`{"RequestType":"Delete","PhysicalResourceId":"pid"}`,
		`{"tick":"tick-outbox","due":"2026-12-10T02:00:00Z"}`,
		`{"ticks":["tick-partitions-create"],"due":"2026-12-10T02:00:00Z"}`,
		`{"tick":"tick-partitions-create","due":"2026-12-10T02:00:00Z","RequestType":"Create"}`)
	if len(posted) != 5 || len(f.got) != 1 || len(b.calls) != 0 {
		t.Fatalf("%q runs=%d calls=%v", posted, len(f.got), b.calls)
	}
	if !strings.Contains(posted[0], `"PhysicalResourceId":"draqen-migrate"`) || !strings.Contains(posted[1], `"PhysicalResourceId":"pid"`) {
		t.Fatalf("%q", posted[:2])
	}
	for _, p := range posted[2:] {
		if !strings.HasPrefix(p, "error") {
			t.Errorf("a refused tick was served: %q", p)
		}
	}
}

func TestProductionBackendFailsClosedOnBadReferences(t *testing.T) {
	var out bytes.Buffer
	in := migrateInputs("x", &out, "DRAQEN_ROLE_SECRET_REFS", "root=ssm:/x")
	if _, err := productionBackend(in); err == nil {
		t.Fatal("a reference outside the login roles must fail")
	}
	if _, err := productionBackend(migrateInputs("x", &out)); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateProfileRefusesDuplicateKeysOnEveryPath(t *testing.T) {
	b := &actionBackend{}
	f := &fakeRun{}
	posted := serveActions(t, f, b,
		`{"action":"status","action":"up"}`,
		`{"RequestType":"Delete","RequestType":"Create","ResourceProperties":{}}`,
		`{"RequestType":"Create","ResourceProperties":{"Contract":"false","Contract":"true"}}`,
		`{"tick":"tick-outbox","tick":"tick-partitions-create","due":"2026-12-10T02:00:00Z"}`)
	if len(posted) != 4 || len(b.calls) != 0 || len(f.got) != 0 {
		t.Fatalf("%q calls=%v runs=%d", posted, b.calls, len(f.got))
	}
	for _, p := range posted {
		if !strings.HasPrefix(p, "error") {
			t.Errorf("served: %q", p)
		}
	}
}

func TestDeleteWithDuplicateKeysInItsPropertiesStillDeletes(t *testing.T) {
	posted := serveActions(t, &fakeRun{}, &actionBackend{}, `{"RequestType":"Delete","PhysicalResourceId":"pid","ResourceProperties":{"a":1,"a":2}}`)
	if len(posted) != 1 || strings.HasPrefix(posted[0], "error") {
		t.Fatalf("%q", posted)
	}
}

func TestDeleteSkipsKeyTrackingBelowItsTopLevelAtAnyDepth(t *testing.T) {
	ok := []string{
		`{"RequestType":"Delete","PhysicalResourceId":"p","ResourceProperties":{"a":1,"a":2}}`,
		`{"RequestType":"Delete","PhysicalResourceId":"p","ResourceProperties":{"child":{"x":1,"x":2}}}`,
		`{"RequestType":"Delete","PhysicalResourceId":"p","ResourceProperties":{"c":{"d":{"x":1,"x":2}}}}`,
		`{"RequestType":"Delete","PhysicalResourceId":"p","ResourceProperties":{"l":[{"x":1,"x":2}]}}`,
		`{"RequestType":"Delete","PhysicalResourceId":"p","ResourceProperties":[{"x":1,"x":2}]}`,
		`{"RequestType":"Delete","PhysicalResourceId":"p","ResourceProperties":` + strings.Repeat("[", 5000) + strings.Repeat("]", 5000) + `}`,
	}
	for _, ev := range ok {
		posted := serveActions(t, &fakeRun{}, &actionBackend{}, ev)
		if len(posted) != 1 || strings.HasPrefix(posted[0], "error") {
			t.Errorf("%.80s: %q", ev, posted)
		}
	}
	bad := []string{
		`{"RequestType":"Delete","RequestType":"Create","ResourceProperties":{}}`,
		`{"RequestType":"Delete","PhysicalResourceId":"a","PhysicalResourceId":"b"}`,
		`{"RequestType":"Delete","requesttype":"Create"}`,
		`{"RequestType":"Delete","ResourceProperties":` + strings.Repeat("[", 12000) + strings.Repeat("]", 12000) + `}`,
	}
	for _, ev := range bad {
		posted := serveActions(t, &fakeRun{}, &actionBackend{}, ev)
		if len(posted) != 1 || !strings.HasPrefix(posted[0], "error") {
			t.Errorf("%s served: %q", ev, posted)
		}
	}
	for _, ev := range []string{
		`{"RequestType":"Create","ResourceProperties":{"c":{"d":{"x":1,"x":2}}}}`,
		`{"RequestType":"Update","ResourceProperties":{"l":[{"x":1,"x":2}]}}`,
		`{"action":"up","extra":{"c":{"x":1,"x":2}}}`,
	} {
		if posted := serveActions(t, &fakeRun{}, &actionBackend{}, ev); !strings.HasPrefix(posted[0], "error") {
			t.Errorf("%s served", ev)
		}
	}
}
