//go:build dbtest

package audit_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// verStore is a store with version history: Put returns a version id, a read without a version gets the latest object (or nothing behind a delete
// marker), a read with a version gets exactly that one. The in-memory Fake has no versions, so it could not show the difference.
type verStore struct {
	objectstore.Store
	mu      sync.Mutex
	vers    map[string][][]byte
	deleted map[string]bool
	asked   []string
	retain  map[string]time.Time
}

func newVerStore(f objectstore.Store) *verStore {
	return &verStore{Store: f, vers: map[string][][]byte{}, deleted: map[string]bool{}, retain: map[string]time.Time{}}
}

func (s *verStore) Put(ctx context.Context, b objectstore.Bucket, k string, r io.Reader, o objectstore.PutOpts) (objectstore.Info, error) {
	body, _ := io.ReadAll(r)
	info, err := s.Store.Put(ctx, b, k, bytes.NewReader(body), o)
	if err != nil {
		return info, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vers[k] = append(s.vers[k], body)
	s.retain[k] = info.RetainUntil
	info.VersionID = fmt.Sprintf("v%d", len(s.vers[k]))
	return info, nil
}

func (s *verStore) Get(_ context.Context, _ objectstore.Bucket, k string, o objectstore.GetOpts) (io.ReadCloser, objectstore.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, o.VersionID)
	vs := s.vers[k]
	var n int
	switch {
	case o.VersionID != "":
		if _, err := fmt.Sscanf(o.VersionID, "v%d", &n); err != nil || n < 1 || n > len(vs) {
			return nil, objectstore.Info{}, ports.NotFound("objectstore", "Get", "version")
		}
	case len(vs) == 0 || s.deleted[k]:
		return nil, objectstore.Info{}, ports.NotFound("objectstore", "Get", "object")
	default:
		n = len(vs)
	}
	return io.NopCloser(bytes.NewReader(vs[n-1])), objectstore.Info{VersionID: fmt.Sprintf("v%d", n), RetainUntil: s.retain[k]}, nil
}

// The verifier reads the version the database recorded: a newer version or a delete marker does not hide the original, an altered original is found,
// and the version really was requested.
func TestRecordedVersionIsReadNotTheLatest(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 2)
	s := newVerStore(r.store)
	if wrote, err := r.anchorer(t, s, audit.MinRetention).AnchorWorkspace(context.Background(), ws); err != nil || !wrote {
		t.Fatalf("anchor %t %v", wrote, err)
	}
	key := fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws)
	v := audit.Verifier{Store: s, CheckHead: true, RequireLock: true}
	verifyOK(t, r.e, ws, v)
	if s.asked[len(s.asked)-1] != "v1" {
		t.Fatalf("asked for version %q, the database recorded v1", s.asked[len(s.asked)-1])
	}
	s.vers[key] = append(s.vers[key], []byte("{}"))
	verifyOK(t, r.e, ws, v)
	s.deleted[key] = true
	verifyOK(t, r.e, ws, v)
	s.vers[key][0] = []byte("{}")
	if rep, err := v.VerifyDB(context.Background(), r.e.openDB(t), ws); err == nil || !rep.AnchorMismatch {
		t.Fatalf("an altered original version was accepted: %v %+v", err, rep)
	}
}

// A recorded version that the store cannot serve is an error, never a silent read of the latest object.
func TestUnservableVersionFailsClosed(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 2, 0)
	r.e.attackAnchors(t, `UPDATE audit_anchors SET s3_version_id = 'v1' WHERE workspace_id = $1`, ws)
	if rep, err := (audit.Verifier{Store: r.store}).VerifyDB(context.Background(), r.e.openDB(t), ws); err == nil {
		t.Fatalf("accepted: %+v", rep)
	}
}
