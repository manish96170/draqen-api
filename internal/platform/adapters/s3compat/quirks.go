package s3compat

import "github.com/manish96170/draqen-api/internal/platform/ports/objectstore"

// Quirk is what one endpoint family supports beyond the common S3 object calls. The table is conservative: a feature is on only where
// it is documented to work, and a deployment may check it with the I49 suite (the suite skips by capability, so a wrong "off" is
// harmless and a wrong "on" fails it).
type Quirk struct {
	PathStyle bool  // addressing the buckets in the path, not in the host name
	Post      bool  // browser POST with a SigV4 policy
	Lock      bool  // Object Lock and versioning through the S3 API
	MaxSingle int64 // largest single PUT of the service, in bytes; the ceiling of a presigned upload
}

const gib = int64(1) << 30

var quirkTable = map[Profile]Quirk{
	ProfileAWS:     {Post: true, Lock: true, MaxSingle: 5 * gib},
	ProfileMinIO:   {PathStyle: true, Post: true, Lock: true, MaxSingle: 5 * gib},
	ProfileFloci:   {PathStyle: true, Lock: true, MaxSingle: 5 * gib},
	ProfileR2:      {PathStyle: true, MaxSingle: 5 * gib},
	ProfileGCS:     {Post: false, MaxSingle: 5 * gib},
	ProfileOCI:     {PathStyle: true, MaxSingle: 5 * gib},
	ProfileGeneric: {PathStyle: true, MaxSingle: 5 * gib},
}

// capsFor lists the presign and lock flags the adapter may report for the profile and presign mode ("auto", "post", "put", "proxy").
// An explicit mode the profile cannot honour is an error: the operator asked for something that would not work.
func capsFor(q Quirk, mode string) (post, put bool, err error) {
	switch mode {
	case "", "auto":
		return q.Post, true, nil
	case "post":
		if !q.Post {
			return false, false, bad("presign mode post is not supported by this endpoint")
		}
		return true, true, nil
	case "put":
		return false, true, nil
	case "proxy":
		return false, false, nil
	}
	return false, false, bad("presign mode")
}

// checkLock refuses lock buckets on an endpoint without Object Lock rather than reporting a capability that is not there.
func checkLock(q Quirk, lock []objectstore.Bucket) error {
	if len(lock) > 0 && !q.Lock {
		return bad("object lock is not available on this endpoint")
	}
	return nil
}
