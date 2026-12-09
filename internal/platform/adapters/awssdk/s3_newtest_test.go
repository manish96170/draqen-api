package awssdk

import (
	"context"
	"net/http/httptest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// newS3Test returns an adapter wired to a fresh s3Server through the real SDK, a clock fixed at 2026-12-08, and the server.
// tbLike is the part of testing.TB that newS3Test uses, so the conformance factory (a conformance.T) can call it too.
type tbLike interface {
	Helper()
	Cleanup(func())
	Fatalf(format string, args ...any)
}

func newS3Test(t tbLike, cfg S3Config) (*S3, *s3Server, *clock.FakeClock) {
	t.Helper()
	srv := &s3Server{objs: map[string]*s3obj{}, lockOn: true}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	cl := s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(ts.URL), UsePathStyle: true, Retryer: aws.NopRetryer{},
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test"}, nil
		})})
	clk := clock.Fake(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC))
	if cfg.Buckets == nil {
		cfg.Buckets = map[objectstore.Bucket]string{objectstore.Files: "files-real", objectstore.Audit: "audit-real"}
	}
	a, err := NewS3(cl, s3.NewPresignClient(cl), clk, cfg)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return a, srv, clk
}
