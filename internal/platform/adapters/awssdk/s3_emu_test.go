//go:build s3emu

package awssdk

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// TestS3Conformance runs the port contract against an S3 compatible emulator (Floci or MinIO; run with -tags s3emu: the plain integration tag is the Postgres job of CI and its vacuous-jobs guard). It skips unless AWS_ENDPOINT_URL is set
// (the SDK reads it itself) and never needs Docker in the default suite. The buckets are created here and left in the emulator.
func TestS3Conformance(t *testing.T) {
	if os.Getenv("AWS_ENDPOINT_URL") == "" {
		t.Skip("AWS_ENDPOINT_URL is not set: no S3 emulator")
	}
	ac, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cl := s3.NewFromConfig(ac, func(o *s3.Options) { o.UsePathStyle = true })
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	files, audit := "draqen-it-files-"+sfx, "draqen-it-audit-"+sfx
	mustCreate(t, cl, files, false)
	mustCreate(t, cl, audit, true)
	a, err := NewS3(cl, s3.NewPresignClient(cl), clock.System(), S3Config{
		Buckets:     map[objectstore.Bucket]string{objectstore.Files: files, objectstore.Audit: audit},
		LockBuckets: []objectstore.Bucket{objectstore.Audit},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Probe(ctx); err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Run("roundtrip", func(t *testing.T) { itRoundTrip(t, a) })
	t.Run("conditional_put", func(t *testing.T) { itConditional(t, a) })
	t.Run("object_lock", func(t *testing.T) { itLock(t, a) })
}

func mustCreate(t *testing.T, cl *s3.Client, name string, lock bool) {
	t.Helper()
	if _, err := cl.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &name, ObjectLockEnabledForBucket: aws.Bool(lock)}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
}

func itRoundTrip(t *testing.T, a *S3) {
	if _, err := a.Put(ctx, objectstore.Files, "it/a b.txt", strings.NewReader("hello"), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	rc, info, err := a.Get(ctx, objectstore.Files, "it/a b.txt", objectstore.GetOpts{Range: &objectstore.Range{Start: 1, End: 3}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "ell" || info.Size != 3 {
		t.Errorf("%q %+v", b, info)
	}
	_, _, err = a.Get(ctx, objectstore.Files, "it/none", objectstore.GetOpts{})
	wantKind(t, err, ports.KindNotFound)
}

func itConditional(t *testing.T, a *S3) {
	o := objectstore.PutOpts{IfNoneMatch: true}
	if _, err := a.Put(ctx, objectstore.Files, "it/once", strings.NewReader("1"), o); err != nil {
		t.Fatal(err)
	}
	_, err := a.Put(ctx, objectstore.Files, "it/once", strings.NewReader("2"), o)
	wantKind(t, err, ports.KindConflict)
}

func itLock(t *testing.T, a *S3) {
	until := time.Now().Add(24 * time.Hour)
	_, err := a.Put(ctx, objectstore.Audit, "it/anchor", strings.NewReader("x"), objectstore.PutOpts{IfNoneMatch: true, RetainUntil: until})
	if err != nil {
		t.Fatal(err)
	}
	hi, err := a.Head(ctx, objectstore.Audit, "it/anchor")
	if err != nil || hi.RetainUntil.Before(until.Add(-time.Minute)) {
		t.Fatalf("%+v %v", hi, err)
	}
	wantKind(t, a.Delete(ctx, objectstore.Audit, "it/anchor"), ports.KindConflict)
	_, err = a.Put(ctx, objectstore.Audit, "it/anchor", strings.NewReader("y"), objectstore.PutOpts{})
	wantKind(t, err, ports.KindConflict)
}
