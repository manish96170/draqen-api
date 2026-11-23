package objectstore

import (
	"context"
	"io"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Store is the object store port (portability.md 3.3). Errors are *ports.Error: KindNotFound (Get, Head), KindConflict (IfNoneMatch on an
// existing key, Delete or overwrite of a locked object), KindUnsupported (an option needs a missing capability), KindInvalid.
type Store interface {
	ports.Adapter
	// Put writes the object, replacing an existing one unless o.IfNoneMatch (then KindConflict when the key exists; needs conditional_put).
	// o.RetainUntil needs object_lock and must be in the future. o.SSE needs server_side_encryption. It never returns a reader-supplied byte count
	// the store did not store: Info.Size is the stored size.
	Put(ctx context.Context, b Bucket, key string, r io.Reader, o PutOpts) (Info, error)
	// Get returns the body and Info. o.Range needs range_get, o.VersionID needs versioning. The caller closes the reader.
	Get(ctx context.Context, b Bucket, key string, o GetOpts) (io.ReadCloser, Info, error)
	// Head returns Info without the body (KindNotFound when absent).
	Head(ctx context.Context, b Bucket, key string) (Info, error)
	// Delete removes the object. Deleting an absent key is not an error (S3 semantics). A locked object gives KindConflict.
	Delete(ctx context.Context, b Bucket, key string) error
	// List returns up to limit objects with the prefix and key > after, in ascending key order, and the cursor for the next page
	// ("" when the listing is complete). limit is 1 to MaxListLimit.
	List(ctx context.Context, b Bucket, prefix string, after string, limit int) ([]Info, string, error)
	// PresignGet returns a URL valid for ttl (0 < ttl <= MaxPresignTTL). The URL is a bearer credential: never log it.
	PresignGet(ctx context.Context, b Bucket, key string, ttl time.Duration, o GetOpts) (string, error)
	// PresignUpload tells the browser how to upload one object of at most c.MaxBytes. Method is POST when presign_post, else PUT when
	// presign_put, else PUT-PROXY. Upload.VerifyAfter is true when the store cannot enforce MaxBytes, ContentType or SHA256 itself.
	PresignUpload(ctx context.Context, b Bucket, key string, ttl time.Duration, c Constraints) (Upload, error)
}
