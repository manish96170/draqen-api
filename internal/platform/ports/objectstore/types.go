package objectstore

import (
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Capability flags of portability.md 3.3 (closed list, see KnownCaps).
const (
	CapPresignPost          ports.Cap = "presign_post"
	CapPresignPut           ports.Cap = "presign_put"
	CapConditionalPut       ports.Cap = "conditional_put"
	CapObjectLock           ports.Cap = "object_lock"
	CapVersioning           ports.Cap = "versioning"
	CapLifecycleExpiry      ports.Cap = "lifecycle_expiry"
	CapMultipart            ports.Cap = "multipart"
	CapServerSideEncryption ports.Cap = "server_side_encryption"
	CapEventNotifications   ports.Cap = "event_notifications"
	CapRangeGet             ports.Cap = "range_get"
)

// KnownCaps is the closed capability list of this port (portability.md 3.3).
func KnownCaps() []ports.Cap {
	return []ports.Cap{CapPresignPost, CapPresignPut, CapConditionalPut, CapObjectLock, CapVersioning, CapLifecycleExpiry,
		CapMultipart, CapServerSideEncryption, CapEventNotifications, CapRangeGet}
}

// Bucket is a logical bucket name; the adapter maps it to a real bucket (draqen.yaml objects.buckets).
type Bucket string

const (
	Files   Bucket = "files"
	Exports Bucket = "exports"
	Mail    Bucket = "mail"
	Audit   Bucket = "audit"
	Site    Bucket = "site"
)

// Buckets returns the closed list in a stable order.
func Buckets() []Bucket { return []Bucket{Files, Exports, Mail, Audit, Site} }

// Upload.Method values.
const (
	MethodPost     = "POST"
	MethodPut      = "PUT"
	MethodPutProxy = "PUT-PROXY"
)

// Limits enforced by every implementation.
const (
	MaxKeyBytes   = 1024
	MaxListLimit  = 1000
	MaxPresignTTL = 7 * 24 * time.Hour
)

// PutOpts are the options of Put (portability.md 3.3 comment: IfNoneMatch, RetainUntil, ContentType, SSE).
// SSE: "" means the store default; any other value is adapter defined (spec gap, owner question) and needs server_side_encryption.
type PutOpts struct {
	IfNoneMatch bool
	RetainUntil time.Time
	ContentType string
	SSE         string
}

// Range is an inclusive byte range as in HTTP: End < 0 means "to the end". Start must be >= 0 and <= End when End >= 0.
type Range struct{ Start, End int64 }

// GetOpts are the options of Get and PresignGet (VersionID, Range). The zero value reads the latest whole object.
type GetOpts struct {
	VersionID string
	Range     *Range
}

// Info describes a stored object (spec names the type only; fields are the minimal set callers need, owner question).
type Info struct {
	Bucket      Bucket
	Key         string
	Size        int64
	ContentType string
	ETag        string
	VersionID   string
	ModTime     time.Time
	RetainUntil time.Time
}

// Constraints bound a presigned upload. MaxBytes must be > 0. SHA256 is "" or 64 lower-case hex characters.
type Constraints struct {
	MaxBytes    int64
	ContentType string
	SHA256      string
}

// Upload is what the browser must do (portability.md 3.3). URL, Fields and Headers can carry bearer credentials: never log them.
type Upload struct {
	Method      string
	URL         string
	Fields      map[string]string
	Headers     map[string]string
	VerifyAfter bool
}
