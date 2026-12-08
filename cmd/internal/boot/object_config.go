package boot

import (
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const (
	envObjectStore = "OBJECT_STORE"
	envLockBuckets = "S3_LOCK_BUCKETS"
	envPathStyle   = "S3_PATH_STYLE"
)

// bucketName is the S3 naming rule (3 to 63 characters, lower case letters, digits, dots and hyphens, alphanumeric ends).
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// ObjectConfig is the S3 store of a process: the real bucket of each logical bucket (S3_BUCKET_<NAME>: FILES, EXPORTS, MAIL, AUDIT, SITE), the
// logical buckets created with Object Lock (S3_LOCK_BUCKETS, comma separated) and S3_PATH_STYLE for Floci and MinIO. Nothing here is a credential:
// those come from the AWS credential chain, and AWS_ENDPOINT_URL is read by the SDK.
type ObjectConfig struct {
	S3        awssdk.S3Config
	PathStyle bool
}

// parseObjects reads OBJECT_STORE. Unset means off (nil). "s3" turns the store on and every setting is then validated: a bucket name that is not a
// valid S3 name, a lock bucket that is unknown, duplicated or not mapped, or no bucket at all is a start-up error.
func parseObjects(get func(string) string) (*ObjectConfig, error) {
	switch strings.ToLower(get(envObjectStore)) {
	case "":
		return nil, nil
	case "s3":
	default:
		return nil, &SafeError{Class: "config", Msg: envObjectStore + " must be s3 (or unset)"}
	}
	c := &ObjectConfig{S3: awssdk.S3Config{Buckets: map[objectstore.Bucket]string{}}, PathStyle: strings.EqualFold(get(envPathStyle), "true")}
	for _, b := range objectstore.Buckets() {
		name := get("S3_BUCKET_" + strings.ToUpper(string(b)))
		switch {
		case name == "":
		case !bucketName.MatchString(name) || strings.Contains(name, ".."):
			return nil, &SafeError{Class: "config", Msg: "S3_BUCKET_" + strings.ToUpper(string(b)) + " is not a valid S3 bucket name"}
		default:
			c.S3.Buckets[b] = name
		}
	}
	if len(c.S3.Buckets) == 0 {
		return nil, &SafeError{Class: "config", Msg: envObjectStore + "=s3 needs at least one S3_BUCKET_<NAME>"}
	}
	return c, c.parseLocks(get(envLockBuckets))
}

func (c *ObjectConfig) parseLocks(list string) error {
	seen := map[objectstore.Bucket]bool{}
	for _, f := range strings.Split(list, ",") {
		b := objectstore.Bucket(strings.TrimSpace(f))
		switch {
		case b == "":
			continue
		case objectstore.ValidateBucket(b) != nil:
			return &SafeError{Class: "config", Msg: envLockBuckets + " names a bucket that is not one of files, exports, mail, audit, site"}
		case c.S3.Buckets[b] == "":
			return &SafeError{Class: "config", Msg: envLockBuckets + " names a bucket that has no S3_BUCKET_<NAME>"}
		case seen[b]:
			return &SafeError{Class: "config", Msg: envLockBuckets + " names a bucket twice"}
		}
		seen[b] = true
		c.S3.LockBuckets = append(c.S3.LockBuckets, b)
	}
	return nil
}

// Require checks that every bucket in mapped has a real bucket and every bucket in locked is a lock bucket.
func (c *ObjectConfig) Require(mapped, locked []objectstore.Bucket) error {
	for _, b := range mapped {
		if c.S3.Buckets[b] == "" {
			return &SafeError{Class: "config", Msg: "S3_BUCKET_" + strings.ToUpper(string(b)) + " is required"}
		}
	}
	for _, b := range locked {
		found := false
		for _, l := range c.S3.LockBuckets {
			found = found || l == b
		}
		if !found {
			return &SafeError{Class: "config", Msg: envLockBuckets + " must list " + string(b) + " (the audit anchor needs Object Lock)"}
		}
	}
	return nil
}
