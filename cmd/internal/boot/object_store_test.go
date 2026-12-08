package boot

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type fakeS3 struct {
	objectstore.Store
	probes atomic.Int32
	err    error
}

func (f *fakeS3) Probe(context.Context) error { f.probes.Add(1); return f.err }

func objPlan(t *testing.T, s *fakeS3, openErr error, kv ...string) *Plan {
	t.Helper()
	cfg, err := parseObjects(getter(append([]string{"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "acme-audit", "S3_LOCK_BUCKETS", "audit"}, kv...)...))
	if err != nil {
		t.Fatal(err)
	}
	p := &Plan{Objects: cfg, s3: func(context.Context, ObjectConfig, clock.Clock) (StoreProber, error) { return s, openErr }}
	p.Options.Clock = clock.System()
	return p
}

var audit = []objectstore.Bucket{objectstore.Audit}

func TestOpenObjectsProbesAndHandsTheStoreToTheOptions(t *testing.T) {
	s := &fakeS3{}
	p := objPlan(t, s, nil)
	if err := p.OpenObjects(context.Background(), audit, audit); err != nil || p.Options.Objects == nil || s.probes.Load() != 1 {
		t.Fatalf("%v %v %d", err, p.Options.Objects, s.probes.Load())
	}
	off := &Plan{}
	if err := off.OpenObjects(context.Background(), audit, audit); err != nil || off.Options.Objects != nil {
		t.Fatal("a plan with the store off must stay off")
	}
	if err := objPlan(t, s, nil).OpenObjects(context.Background(), []objectstore.Bucket{objectstore.Files}, nil); err == nil {
		t.Error("a required bucket that is not configured must stop the start")
	}
}

func TestOpenObjectsFailsClosedAndNeverPrintsTheCause(t *testing.T) {
	for name, p := range map[string]*Plan{
		"probe": objPlan(t, &fakeS3{err: errors.New("secret-bucket-text")}, nil),
		"open":  objPlan(t, &fakeS3{}, errors.New("secret-bucket-text")),
	} {
		err := p.OpenObjects(context.Background(), audit, audit)
		if err == nil || p.Options.Objects != nil || strings.Contains(Describe(err).Detail, "secret") {
			t.Errorf("%s: %v objects=%v", name, err, p.Options.Objects)
		}
	}
	p := objPlan(t, &fakeS3{}, nil)
	p.Objects.S3.LockBuckets = nil
	if err := p.OpenObjects(context.Background(), audit, audit); err == nil {
		t.Error("the audit bucket must be a lock bucket")
	}
}
