package awssdk

import (
	"context"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// DefaultMaxPutBytes bounds the memory one Put may use (the body is buffered so the SDK can sign and retry it). Larger objects go through
// a presigned upload; multipart is not a capability of this adapter.
const DefaultMaxPutBytes = 64 << 20

// S3Config maps the logical buckets to real ones and declares what the buckets were created with. Nothing here is a credential.
type S3Config struct {
	// Buckets maps a logical bucket to the real bucket name (draqen.yaml objects.buckets). A logical bucket not listed is KindInvalid.
	Buckets map[objectstore.Bucket]string
	// LockBuckets are the logical buckets created with Object Lock (and so versioned). object_lock and versioning are reported only when
	// the list is not empty; Put with RetainUntil is accepted only for these buckets, and Probe checks that S3 reports the lock enabled.
	LockBuckets []objectstore.Bucket
	// LockMode is the retention mode of RetainUntil: "COMPLIANCE" (default, what the audit anchor needs) or "GOVERNANCE".
	LockMode string
	// KMSKeyID is the key of PutOpts.SSE "aws:kms" ("" selects the AWS managed key).
	KMSKeyID string
	// MaxPutBytes is the largest body of Put; 0 means DefaultMaxPutBytes.
	MaxPutBytes int64
}

// S3 implements objectstore.Store over the S3 API. It logs nothing; errors are *ports.Error that print no provider text.
type S3 struct {
	c    S3Client
	p    S3Presigner
	clk  clock.Clock
	cfg  S3Config
	caps ports.Caps
}

var _ objectstore.Store = (*S3)(nil)

// NewS3 builds the adapter. presign may be nil (then presign_put is not reported and the presign methods are KindUnsupported).
func NewS3(c S3Client, presign S3Presigner, clk clock.Clock, cfg S3Config) (*S3, error) {
	if c == nil || clk == nil || len(cfg.Buckets) == 0 {
		return nil, ports.Invalid("objectstore", "NewS3", "client, clock and buckets are required")
	}
	if cfg.LockMode == "" {
		cfg.LockMode = "COMPLIANCE"
	}
	if cfg.LockMode != "COMPLIANCE" && cfg.LockMode != "GOVERNANCE" || cfg.MaxPutBytes < 0 {
		return nil, ports.Invalid("objectstore", "NewS3", "lock mode or put limit")
	}
	if cfg.MaxPutBytes == 0 {
		cfg.MaxPutBytes = DefaultMaxPutBytes
	}
	for _, lb := range cfg.LockBuckets {
		if cfg.Buckets[lb] == "" {
			return nil, ports.Invalid("objectstore", "NewS3", "lock bucket is not mapped")
		}
	}
	flags := []ports.Cap{objectstore.CapConditionalPut, objectstore.CapRangeGet, objectstore.CapServerSideEncryption}
	if len(cfg.LockBuckets) > 0 {
		flags = append(flags, objectstore.CapObjectLock, objectstore.CapVersioning)
	}
	if presign != nil {
		flags = append(flags, objectstore.CapPresignPut)
	}
	return &S3{c: c, p: presign, clk: clk, cfg: cfg, caps: ports.NewCaps(flags, nil)}, nil
}

// NewS3FromConfig builds the SDK client and presigner from a loaded config. pathStyle is needed by Floci and MinIO.
func NewS3FromConfig(ac aws.Config, pathStyle bool, clk clock.Clock, cfg S3Config) (*S3, error) {
	cl := s3.NewFromConfig(ac, func(o *s3.Options) { o.UsePathStyle = pathStyle })
	return NewS3(cl, s3.NewPresignClient(cl), clk, cfg)
}

func (*S3) Provider() string { return "aws" }

func (s *S3) Caps() ports.Caps { return s.caps.Clone() }

// String and GoString keep configuration and content out of logs.
func (*S3) String() string   { return "awssdk.S3(redacted)" }
func (*S3) GoString() string { return "awssdk.S3(redacted)" }

func (s *S3) isLockBucket(b objectstore.Bucket) bool {
	for _, lb := range s.cfg.LockBuckets {
		if lb == b {
			return true
		}
	}
	return false
}

// bucket validates a logical bucket and returns the real name.
func (s *S3) bucket(op string, b objectstore.Bucket) (string, error) {
	if err := objectstore.ValidateBucket(b); err != nil {
		return "", err
	}
	name := s.cfg.Buckets[b]
	if name == "" {
		return "", ports.Invalid("objectstore", op, "bucket is not configured")
	}
	return name, nil
}

// target validates the context, bucket and key of one object call.
func (s *S3) target(ctx context.Context, op string, b objectstore.Bucket, key string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", mapErr(op, err)
	}
	name, err := s.bucket(op, b)
	if err != nil {
		return "", err
	}
	return name, objectstore.ValidateKey(key)
}

// Probe checks every configured bucket (and the lock configuration of the lock buckets); the failure is sanitised.
func (s *S3) Probe(ctx context.Context) error {
	names := make([]string, 0, len(s.cfg.Buckets))
	for _, n := range s.cfg.Buckets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if _, err := s.c.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &n}); err != nil {
			return mapErr("Probe", err)
		}
	}
	for _, lb := range s.cfg.LockBuckets {
		out, err := s.c.GetObjectLockConfiguration(ctx, &s3.GetObjectLockConfigurationInput{Bucket: ptr(s.cfg.Buckets[lb])})
		if err != nil {
			return mapErr("Probe", err)
		}
		if out.ObjectLockConfiguration == nil || out.ObjectLockConfiguration.ObjectLockEnabled != "Enabled" {
			return &ports.Error{Kind: ports.KindInvalid, Port: "objectstore", Op: "Probe", Detail: "object lock is not enabled on a lock bucket"}
		}
	}
	return nil
}
