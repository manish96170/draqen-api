//go:build s3emu

package s3compat

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// TestEmulatorConformance runs the I49 suite against MinIO or Floci (run with -tags s3emu). It skips unless DRAQEN_S3_EMU_ENDPOINT is set
// and never needs Docker in the default suite. Keys come from DRAQEN_S3_EMU_KEY and DRAQEN_S3_EMU_SECRET through a resolver, like a ref.
// Every case creates its own pair of buckets (one with Object Lock) and leaves them in the emulator; the clock is real.
func TestEmulatorConformance(t *testing.T) {
	ep := os.Getenv("DRAQEN_S3_EMU_ENDPOINT")
	if ep == "" {
		t.Skip("DRAQEN_S3_EMU_ENDPOINT is not set: no S3 emulator")
	}
	res := func(context.Context, string) (Credentials, error) {
		return Credentials{AccessKeyID: os.Getenv("DRAQEN_S3_EMU_KEY"), SecretAccessKey: os.Getenv("DRAQEN_S3_EMU_SECRET")}, nil
	}
	prof := Profile(os.Getenv("DRAQEN_S3_EMU_PROFILE"))
	if prof == "" {
		prof = ProfileMinIO
	}
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
		sfx := fmt.Sprintf("%d", time.Now().UnixNano())
		files, audit := "draqen-it-files-"+sfx, "draqen-it-audit-"+sfx
		cfg := Config{Profile: prof, Endpoint: ep, AllowHTTP: true, Region: "us-east-1", CredentialsRef: "emu", Resolver: res, Presign: "auto",
			Objects: awssdk.S3Config{Buckets: map[objectstore.Bucket]string{objectstore.Files: files, objectstore.Audit: audit},
				LockBuckets: []objectstore.Bucket{objectstore.Audit}}}
		s, err := New(bg, cfg)
		if err != nil {
			t.Fatalf("%v", err)
		}
		cr, _ := res(bg, "")
		cl := s3.New(s3.Options{Region: "us-east-1", UsePathStyle: true, BaseEndpoint: aws.String(ep), Credentials: aws.CredentialsProviderFunc(
			func(context.Context) (aws.Credentials, error) {
				return aws.Credentials{AccessKeyID: cr.AccessKeyID, SecretAccessKey: cr.SecretAccessKey}, nil
			})})
		for name, lock := range map[string]bool{files: false, audit: true} {
			if _, err := cl.CreateBucket(bg, &s3.CreateBucketInput{Bucket: &name, ObjectLockEnabledForBucket: aws.Bool(lock)}); err != nil {
				t.Fatalf("create bucket: %v", err)
			}
		}
		return conformance.ObjectStoreSubject{Store: s, Bucket: objectstore.Files, LockBucket: objectstore.Audit, Now: clock.System().Now}
	})
}
