package s3compat

import (
	"context"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// MaxPutCeiling is the largest Objects.MaxPutBytes: a Put body is buffered in memory, so the limit is bounded here, not only by config.
const MaxPutCeiling = 256 << 20

// ProxyURL returns the URL of the application's own upload endpoint (PUT-PROXY); the server owns that route, so the adapter cannot build it.
type ProxyURL func(b objectstore.Bucket, key string, ttl time.Duration, c objectstore.Constraints) (string, error)

// Config is objects.* of draqen.yaml plus the injected collaborators. Nothing in it is a secret: the keys come from CredentialsRef.
type Config struct {
	Profile        Profile // "" detects it from the endpoint host
	Endpoint       string
	Region         string
	PathStyle      bool
	Namespace      string // OCI object storage namespace, used to build the endpoint when Endpoint is empty
	AllowHTTP      bool   // dev flag: plain http endpoints (MinIO or Floci on localhost)
	AllowLinkLocal bool   // explicit opt-in to link-local and metadata hosts
	CredentialsRef string
	Presign        string // auto, post, put or proxy
	Objects        awssdk.S3Config

	Resolver Resolver
	Loader   awssdk.Loader
	Proxy    ProxyURL
	Clock    clock.Clock
}

// Store implements objectstore.Store for an S3 compatible endpoint. The object calls are the embedded awssdk adapter.
type Store struct {
	*awssdk.S3
	ep    Endpoint
	cfg   Config
	creds aws.CredentialsProvider
	caps  ports.Caps
}

var _ objectstore.Store = (*Store)(nil)

// New validates the configuration, builds the SDK client for the resolved endpoint and the adapter around it.
func New(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	ep, err := Resolve(cfg)
	if err != nil {
		return nil, err
	}
	q := quirkTable[ep.Profile]
	post, put, err := capsFor(q, cfg.Presign)
	if err != nil {
		return nil, err
	}
	if err := checkLock(q, cfg.Objects.LockBuckets); err != nil {
		return nil, err
	}
	if cfg.Objects.MaxPutBytes < 0 || cfg.Objects.MaxPutBytes > MaxPutCeiling {
		return nil, bad("max put bytes is out of range")
	}
	cr, err := provider(ctx, cfg.CredentialsRef, cfg.Resolver, cfg.Loader)
	if err != nil {
		return nil, err
	}
	cl := s3.New(s3.Options{Region: ep.Region, UsePathStyle: ep.PathStyle, Credentials: cr, HTTPClient: guardedClient(cfg.AllowLinkLocal),
		BaseEndpoint: baseURL(ep), RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired})
	in, err := awssdk.NewS3(cl, s3.NewPresignClient(cl), cfg.Clock, cfg.Objects)
	if err != nil {
		return nil, err
	}
	return &Store{S3: in, ep: ep, cfg: cfg, creds: cr, caps: finalCaps(in.Caps(), post, put)}, nil
}

func baseURL(ep Endpoint) *string {
	if ep.URL == "" {
		return nil
	}
	return aws.String(ep.URL)
}

func finalCaps(c ports.Caps, post, put bool) ports.Caps {
	c.Flags[objectstore.CapPresignPost] = post
	c.Flags[objectstore.CapPresignPut] = put
	return c
}

func (*Store) Provider() string { return "s3compat" }

// Endpoint returns the resolved profile, region and addressing (no credentials).
func (s *Store) Endpoint() Endpoint { return s.ep }

func (s *Store) Caps() ports.Caps { return s.caps.Clone() }

func (*Store) String() string   { return "s3compat.Store(redacted)" }
func (*Store) GoString() string { return "s3compat.Store(redacted)" }
