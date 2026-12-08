package awssdk

import (
	"context"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// PresignGet returns a signed GET URL. The URL is a bearer credential and is never logged here.
func (s *S3) PresignGet(ctx context.Context, b objectstore.Bucket, key string, ttl time.Duration, o objectstore.GetOpts) (string, error) {
	bucket, err := s.target(ctx, "PresignGet", b, key)
	if err != nil {
		return "", err
	}
	if err := s.checkGet("PresignGet", o); err != nil {
		return "", err
	}
	if err := objectstore.ValidateTTL(ttl); err != nil {
		return "", err
	}
	if s.p == nil {
		return "", ports.Unsupported("objectstore", "PresignGet", "no presigner")
	}
	in := &s3.GetObjectInput{Bucket: &bucket, Key: &key, Range: rangeHeader(o.Range)}
	if o.VersionID != "" {
		in.VersionId = aws.String(o.VersionID)
	}
	req, err := s.p.PresignGetObject(ctx, in, func(po *s3.PresignOptions) { po.Expires = ttl })
	if err != nil {
		return "", mapErr("PresignGet", err)
	}
	return req.URL, nil
}

// PresignUpload returns a signed PUT. S3 cannot enforce MaxBytes or SHA256 on a presigned PUT, so VerifyAfter is always true; the content
// type, when given, is part of the signature. presign_post is not reported (the SDK has no POST policy signer).
func (s *S3) PresignUpload(ctx context.Context, b objectstore.Bucket, key string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error) {
	bucket, err := s.target(ctx, "PresignUpload", b, key)
	if err != nil {
		return objectstore.Upload{}, err
	}
	if err := objectstore.ValidateTTL(ttl); err != nil {
		return objectstore.Upload{}, err
	}
	if err := objectstore.ValidateConstraints(c); err != nil {
		return objectstore.Upload{}, err
	}
	if s.p == nil {
		return objectstore.Upload{}, ports.Unsupported("objectstore", "PresignUpload", "capability "+string(objectstore.CapPresignPut))
	}
	in := &s3.PutObjectInput{Bucket: &bucket, Key: &key}
	headers := map[string]string{}
	if c.ContentType != "" {
		in.ContentType, headers["content-type"] = aws.String(c.ContentType), c.ContentType
	}
	req, err := s.p.PresignPutObject(ctx, in, func(po *s3.PresignOptions) { po.Expires = ttl })
	if err != nil {
		return objectstore.Upload{}, mapErr("PresignUpload", err)
	}
	return objectstore.Upload{Method: objectstore.MethodPut, URL: req.URL, Fields: map[string]string{}, Headers: headers, VerifyAfter: true}, nil
}
