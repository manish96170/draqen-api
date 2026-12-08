package awssdk

import (
	"context"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// Get streams the body: the caller closes it and decides how much to read (no byte of it is buffered here). The body is bound to ctx.
func (s *S3) Get(ctx context.Context, b objectstore.Bucket, key string, o objectstore.GetOpts) (io.ReadCloser, objectstore.Info, error) {
	bucket, err := s.target(ctx, "Get", b, key)
	if err != nil {
		return nil, objectstore.Info{}, err
	}
	if err := s.checkGet("Get", o); err != nil {
		return nil, objectstore.Info{}, err
	}
	in := &s3.GetObjectInput{Bucket: &bucket, Key: &key, Range: rangeHeader(o.Range)}
	if o.VersionID != "" {
		in.VersionId = aws.String(o.VersionID)
	}
	out, err := s.c.GetObject(ctx, in)
	if err != nil {
		return nil, objectstore.Info{}, mapErr("Get", err)
	}
	info := objectstore.Info{Bucket: b, Key: key, Size: aws.ToInt64(out.ContentLength), ContentType: aws.ToString(out.ContentType),
		ETag: trimETag(out.ETag), VersionID: aws.ToString(out.VersionId), ModTime: aws.ToTime(out.LastModified),
		RetainUntil: aws.ToTime(out.ObjectLockRetainUntilDate)}
	return out.Body, info, nil
}

// checkGet validates the Get options and the capabilities they need.
func (s *S3) checkGet(op string, o objectstore.GetOpts) error {
	if o.VersionID != "" {
		if err := s.caps.Require("objectstore", op, objectstore.CapVersioning); err != nil {
			return err
		}
	}
	return objectstore.ValidateRange(o.Range)
}

func rangeHeader(r *objectstore.Range) *string {
	switch {
	case r == nil:
		return nil
	case r.End < 0:
		return aws.String(fmt.Sprintf("bytes=%d-", r.Start))
	}
	return aws.String(fmt.Sprintf("bytes=%d-%d", r.Start, r.End))
}

// Head returns the metadata, including the retention date of a locked object.
func (s *S3) Head(ctx context.Context, b objectstore.Bucket, key string) (objectstore.Info, error) {
	bucket, err := s.target(ctx, "Head", b, key)
	if err != nil {
		return objectstore.Info{}, err
	}
	out, err := s.c.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &bucket, Key: &key})
	if err != nil {
		return objectstore.Info{}, mapErr("Head", err)
	}
	return objectstore.Info{Bucket: b, Key: key, Size: aws.ToInt64(out.ContentLength), ContentType: aws.ToString(out.ContentType),
		ETag: trimETag(out.ETag), VersionID: aws.ToString(out.VersionId), ModTime: aws.ToTime(out.LastModified),
		RetainUntil: aws.ToTime(out.ObjectLockRetainUntilDate)}, nil
}

// Delete removes the object; an absent key is not an error. A lock bucket checks the retention first (a plain delete on a versioned bucket
// would only add a delete marker over the locked version), so a locked object is KindConflict. The check is best-effort and not atomic
// with the delete (see the note on Put): the bucket policy must deny delete-marker creation under lock prefixes.
func (s *S3) Delete(ctx context.Context, b objectstore.Bucket, key string) error {
	bucket, err := s.target(ctx, "Delete", b, key)
	if err != nil {
		return err
	}
	if s.isLockBucket(b) {
		if err := s.refuseLocked(ctx, "Delete", bucket, key); err != nil {
			return err
		}
	}
	if _, err := s.c.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: &key}); err != nil {
		if e := mapErr("Delete", err); ports.KindOf(e) != ports.KindNotFound {
			return e
		}
	}
	return nil
}
