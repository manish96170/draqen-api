package awssdk

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// TestObjectStoreConformance runs the shared I49 suite through the real SDK against the in-process S3 stand-in of s3_server_test.go.
// The same suite runs against an S3 emulator in TestS3Conformance (build tag s3emu).
func TestObjectStoreConformance(t *testing.T) {
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
		a, _, clk := newS3Test(t, lockCfg())
		return conformance.ObjectStoreSubject{Store: a, Bucket: objectstore.Files, LockBucket: objectstore.Audit, Now: clk.Now, Advance: clk.Advance}
	})
}

func TestObjectStoreConformanceWithoutLockOrPresign(t *testing.T) {
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
		a, _, clk := newS3Test(t, S3Config{})
		return conformance.ObjectStoreSubject{Store: a, Now: clk.Now, Advance: clk.Advance}
	})
}
