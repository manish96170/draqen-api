package s3compat

import (
	"context"
	"strconv"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// PresignUpload picks the strongest method the endpoint and the configured mode allow: POST with a signed policy, else a presigned PUT,
// else PUT-PROXY through the application. MaxBytes above the service's single-PUT ceiling is refused as KindLimit.
func (s *Store) PresignUpload(ctx context.Context, b objectstore.Bucket, key string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.Upload{}, ports.Sanitize("objectstore", "PresignUpload", err)
	}
	if err := objectstore.ValidateKey(key); err != nil {
		return objectstore.Upload{}, err
	}
	if err := objectstore.ValidateTTL(ttl); err != nil {
		return objectstore.Upload{}, err
	}
	if err := objectstore.ValidateConstraints(c); err != nil {
		return objectstore.Upload{}, err
	}
	if c.MaxBytes > quirkTable[s.ep.Profile].MaxSingle {
		return objectstore.Upload{}, &ports.Error{Kind: ports.KindLimit, Port: "objectstore", Op: "PresignUpload", Detail: "max bytes above the single upload limit"}
	}
	caps := s.caps
	switch {
	case caps.Has(objectstore.CapPresignPost):
		return s.postUpload(ctx, b, key, ttl, c)
	case caps.Has(objectstore.CapPresignPut):
		return s.S3.PresignUpload(ctx, b, key, ttl, c)
	}
	return s.proxyUpload(b, key, ttl, c)
}

func (s *Store) proxyUpload(b objectstore.Bucket, key string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error) {
	if s.cfg.Proxy == nil {
		return objectstore.Upload{}, ports.Unsupported("objectstore", "PresignUpload", "no proxy upload route")
	}
	u, err := s.cfg.Proxy(b, key, ttl, c)
	if err != nil || u == "" {
		return objectstore.Upload{}, ports.Invalid("objectstore", "PresignUpload", "proxy upload route")
	}
	up := objectstore.Upload{Method: objectstore.MethodPutProxy, URL: u, Fields: map[string]string{}, VerifyAfter: true,
		Headers: map[string]string{"x-max-bytes": strconv.FormatInt(c.MaxBytes, 10)}}
	if c.ContentType != "" {
		up.Headers["content-type"] = c.ContentType
	}
	return up, nil
}
