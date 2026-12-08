package awssdk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// Atomicity limits (read before relying on retention): S3 offers no conditional guard for an unconditional write or a delete. A write with
// RetainUntil is therefore always create-only (If-None-Match: *, so any earlier write to the key makes it KindConflict, atomically), but
// a plain Put or Delete on a lock bucket only does a best-effort HEAD first, and a locked version can appear between that HEAD and the
// write. In a versioned bucket such a write adds a new current version beside the retained one, and a delete adds a delete marker. The
// infrastructure (IAM and bucket policy, F27) must restrict who may write under lock prefixes, and consumers that need immutability must
// use create-only writes. Every Put sends a SHA-256 checksum, which S3 requires for a write with Object Lock parameters.
//
// Put writes the object. IfNoneMatch sends If-None-Match: * (a 412 is KindConflict). RetainUntil sets the Object Lock mode and date and is
// accepted only for a lock bucket; an overwrite of a locked object is refused here as KindConflict, because S3 would otherwise create a new
// version beside the locked one. The body is read once into memory up to MaxPutBytes (more is KindLimit) so the SDK can sign and retry it.
func (s *S3) Put(ctx context.Context, b objectstore.Bucket, key string, r io.Reader, o objectstore.PutOpts) (objectstore.Info, error) {
	bucket, err := s.target(ctx, "Put", b, key)
	if err != nil {
		return objectstore.Info{}, err
	}
	if r == nil {
		return objectstore.Info{}, ports.Invalid("objectstore", "Put", "nil reader")
	}
	in := &s3.PutObjectInput{Bucket: &bucket, Key: &key}
	if err := s.putOpts(in, b, o); err != nil {
		return objectstore.Info{}, err
	}
	data, err := io.ReadAll(io.LimitReader(r, s.cfg.MaxPutBytes+1))
	if err != nil {
		return objectstore.Info{}, mapErr("Put", err)
	}
	if int64(len(data)) > s.cfg.MaxPutBytes {
		return objectstore.Info{}, &ports.Error{Kind: ports.KindLimit, Port: "objectstore", Op: "Put", Detail: "object too large"}
	}
	if s.isLockBucket(b) && in.IfNoneMatch == nil {
		if err := s.refuseLocked(ctx, "Put", bucket, key); err != nil {
			return objectstore.Info{}, err
		}
	}
	sum := sha256.Sum256(data)
	in.Body, in.ContentLength = bytes.NewReader(data), aws.Int64(int64(len(data)))
	in.ChecksumAlgorithm, in.ChecksumSHA256 = types.ChecksumAlgorithmSha256, aws.String(base64.StdEncoding.EncodeToString(sum[:]))
	out, err := s.c.PutObject(ctx, in)
	if err != nil {
		return objectstore.Info{}, mapPutErr(in, err)
	}
	return objectstore.Info{Bucket: b, Key: key, Size: int64(len(data)), ContentType: o.ContentType, ETag: trimETag(out.ETag),
		VersionID: aws.ToString(out.VersionId), ModTime: s.clk.Now(), RetainUntil: o.RetainUntil}, nil
}

// putOpts validates o against the capabilities and fills the option fields of in.
func (s *S3) putOpts(in *s3.PutObjectInput, b objectstore.Bucket, o objectstore.PutOpts) error {
	if o.IfNoneMatch || !o.RetainUntil.IsZero() {
		in.IfNoneMatch = aws.String("*") // a locked write is always create-only: the only atomic guard against a second version
	}
	if o.ContentType != "" {
		in.ContentType = aws.String(o.ContentType)
	}
	if !o.RetainUntil.IsZero() {
		if !s.isLockBucket(b) {
			return ports.Unsupported("objectstore", "Put", "capability "+string(objectstore.CapObjectLock))
		}
		if !o.RetainUntil.After(s.clk.Now()) {
			return ports.Invalid("objectstore", "Put", "RetainUntil must be in the future")
		}
		t := o.RetainUntil.UTC()
		in.ObjectLockMode, in.ObjectLockRetainUntilDate = types.ObjectLockMode(s.cfg.LockMode), &t
	}
	switch o.SSE {
	case "":
	case "AES256":
		in.ServerSideEncryption = types.ServerSideEncryptionAes256
	case "aws:kms":
		in.ServerSideEncryption = types.ServerSideEncryptionAwsKms
		if s.cfg.KMSKeyID != "" {
			in.SSEKMSKeyId = aws.String(s.cfg.KMSKeyID)
		}
	default:
		return ports.Invalid("objectstore", "Put", "SSE must be AES256 or aws:kms")
	}
	return nil
}

// mapPutErr is mapErr, except that for a conditional create both answers S3 gives when it did not create the object (412 PreconditionFailed
// and 409 ConditionalRequestConflict, a concurrent write to the key) are KindConflict.
func mapPutErr(in *s3.PutObjectInput, err error) error {
	e := mapErr("Put", err)
	var ae smithy.APIError
	if in.IfNoneMatch != nil && errors.As(err, &ae) && ae.ErrorCode() == "ConditionalRequestConflict" {
		return &ports.Error{Kind: ports.KindConflict, Port: "objectstore", Op: "Put", Detail: ae.ErrorCode()}
	}
	return e
}

// refuseLocked is KindConflict when the object exists and its retention has not passed. An absent object is fine.
func (s *S3) refuseLocked(ctx context.Context, op, bucket, key string) error {
	out, err := s.c.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &bucket, Key: &key})
	if err != nil {
		if e := mapErr(op, err); ports.KindOf(e) != ports.KindNotFound {
			return e
		}
		return nil
	}
	if out.ObjectLockRetainUntilDate != nil && out.ObjectLockRetainUntilDate.After(s.clk.Now()) {
		return &ports.Error{Kind: ports.KindConflict, Port: "objectstore", Op: op, Detail: "object locked"}
	}
	return nil
}

func trimETag(e *string) string { return strings.Trim(aws.ToString(e), `"`) }
