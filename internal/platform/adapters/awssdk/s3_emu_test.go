//go:build s3emu

package awssdk

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// TestS3Conformance runs the shared I49 ObjectStore suite against an S3 compatible emulator (Floci or MinIO; run with -tags s3emu: the plain
// integration tag is the Postgres job of CI and its vacuous-jobs guard). It skips unless AWS_ENDPOINT_URL is set (the SDK reads it itself)
// and never needs Docker in the default suite. Every case creates its own pair of buckets (one with Object Lock) and leaves them in the
// emulator. The clock is real, so the suite skips the "after the retention date" step.
func TestS3Conformance(t *testing.T) {
	if os.Getenv("AWS_ENDPOINT_URL") == "" {
		t.Skip("AWS_ENDPOINT_URL is not set: no S3 emulator")
	}
	ac, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cl := s3.NewFromConfig(ac, func(o *s3.Options) { o.UsePathStyle = true })
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
		sfx := fmt.Sprintf("%d", time.Now().UnixNano())
		files, audit := "draqen-it-files-"+sfx, "draqen-it-audit-"+sfx
		mustCreate(t, cl, files, false)
		mustCreate(t, cl, audit, true)
		a, err := NewS3(cl, s3.NewPresignClient(cl), clock.System(), S3Config{
			Buckets:     map[objectstore.Bucket]string{objectstore.Files: files, objectstore.Audit: audit},
			LockBuckets: []objectstore.Bucket{objectstore.Audit},
		})
		if err != nil {
			t.Fatalf("%v", err)
		}
		return conformance.ObjectStoreSubject{Store: a, Bucket: objectstore.Files, LockBucket: objectstore.Audit, Now: clock.System().Now}
	})
}

func mustCreate(t conformance.T, cl *s3.Client, name string, lock bool) {
	t.Helper()
	if _, err := cl.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &name, ObjectLockEnabledForBucket: aws.Bool(lock)}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
}
