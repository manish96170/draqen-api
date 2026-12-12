package main

import (
	"strings"
	"testing"
)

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
