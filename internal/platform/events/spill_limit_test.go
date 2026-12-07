package events

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type sinkStore struct {
	objectstore.Store
	puts int
}

func (s *sinkStore) Put(_ context.Context, _ objectstore.Bucket, _ string, r io.Reader, _ objectstore.PutOpts) (objectstore.Info, error) {
	s.puts++
	_, _ = io.Copy(io.Discard, r)
	return objectstore.Info{}, nil
}

func TestSpillStopsAtMaxSpillBytesWhichTheResolverAlsoReads(t *testing.T) {
	st := &sinkStore{}
	u := &Unit{ws: ws1, deps: Deps{Store: st}}
	pad := func(n int) []byte {
		return []byte(`{"v":1,"p":"` + strings.Repeat("a", n-len(`{"v":1,"p":""}`)) + `"}`)
	}
	if _, key, err := u.spill(context.Background(), newID(), pad(MaxSpillBytes), at0); err != nil || key == "" || st.puts != 1 {
		t.Fatalf("exactly the maximum: %q %v puts=%d", key, err, st.puts)
	}
	if _, _, err := u.spill(context.Background(), newID(), pad(MaxSpillBytes+1), at0); err == nil || st.puts != 1 {
		t.Fatalf("above the maximum must be refused before any Put: %v puts=%d", err, st.puts)
	}
}
