package awssdk

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// List returns one page in ascending key order. The cursor is the last key of a truncated page ("" when complete), so it is the after
// argument of the next call, as in the Fake. The listing carries no content type or retention.
func (s *S3) List(ctx context.Context, b objectstore.Bucket, prefix, after string, limit int) ([]objectstore.Info, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", mapErr("List", err)
	}
	bucket, err := s.bucket("List", b)
	if err != nil {
		return nil, "", err
	}
	if limit < 1 || limit > objectstore.MaxListLimit {
		return nil, "", ports.Invalid("objectstore", "List", "limit out of range")
	}
	in := &s3.ListObjectsV2Input{Bucket: &bucket, MaxKeys: aws.Int32(int32(limit))}
	if prefix != "" {
		in.Prefix = &prefix
	}
	if after != "" {
		in.StartAfter = &after
	}
	out, err := s.c.ListObjectsV2(ctx, in)
	if err != nil {
		return nil, "", mapErr("List", err)
	}
	infos := make([]objectstore.Info, 0, len(out.Contents))
	for _, o := range out.Contents {
		infos = append(infos, objectstore.Info{Bucket: b, Key: aws.ToString(o.Key), Size: aws.ToInt64(o.Size), ETag: trimETag(o.ETag),
			ModTime: aws.ToTime(o.LastModified)})
	}
	if aws.ToBool(out.IsTruncated) && len(infos) > 0 {
		return infos, infos[len(infos)-1].Key, nil
	}
	return infos, "", nil
}
