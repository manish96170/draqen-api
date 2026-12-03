//go:build dbtest

package audit_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// versionProbe reports a version id on put and records the version a reader asks for (a real versioned store would return the latest object
// when none is asked for, which a newer version or a delete marker can replace).
type versionProbe struct {
	objectstore.Store
	requested string
}

func (s *versionProbe) Put(ctx context.Context, b objectstore.Bucket, k string, r io.Reader, o objectstore.PutOpts) (objectstore.Info, error) {
	info, err := s.Store.Put(ctx, b, k, r, o)
	if err == nil {
		info.VersionID = "stored-version-1"
	}
	return info, err
}

func (s *versionProbe) Get(ctx context.Context, b objectstore.Bucket, k string, o objectstore.GetOpts) (io.ReadCloser, objectstore.Info, error) {
	s.requested = o.VersionID
	return s.Store.Get(ctx, b, k, objectstore.GetOpts{})
}

func TestReviewRecordedVersionIsRequested(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 2)
	s := &versionProbe{Store: r.store}
	if wrote, err := r.anchorer(t, s, 24*time.Hour).AnchorWorkspace(context.Background(), ws); err != nil || !wrote {
		t.Fatalf("anchor %t %v", wrote, err)
	}
	_, _ = (audit.Verifier{Store: s, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws)
	if s.requested != "stored-version-1" {
		t.Fatalf("verifier requested version %q, the database recorded stored-version-1", s.requested)
	}
}
