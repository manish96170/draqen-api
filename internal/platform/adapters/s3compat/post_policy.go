package s3compat

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const (
	algo     = "AWS4-HMAC-SHA256"
	dateFmt  = "20060102T150405Z"
	expireFm = "2006-01-02T15:04:05.000Z"
)

// postUpload signs a browser POST policy (SigV4). The policy binds bucket, key, size range, content type and (when given) the SHA-256, so
// the store enforces them; VerifyAfter stays true only when a checksum was requested, as an emulator may ignore the condition.
func (s *Store) postUpload(ctx context.Context, b objectstore.Bucket, key string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error) {
	fail := func(err error) (objectstore.Upload, error) {
		return objectstore.Upload{}, ports.Sanitize("objectstore", "PresignUpload", err)
	}
	bucket, ok := s.cfg.Objects.Buckets[b]
	if !ok || bucket == "" {
		return objectstore.Upload{}, ports.Invalid("objectstore", "PresignUpload", "bucket is not configured")
	}
	cr, err := s.creds.Retrieve(ctx)
	if err != nil {
		return fail(err)
	}
	now := s.cfg.Clock.Now().UTC()
	stamp, scope := now.Format(dateFmt), now.Format("20060102")+"/"+s.ep.Region+"/s3/aws4_request"
	fields := map[string]string{"key": key, "x-amz-algorithm": algo, "x-amz-credential": cr.AccessKeyID + "/" + scope, "x-amz-date": stamp}
	conds := []any{map[string]string{"bucket": bucket}, map[string]string{"key": key}, []any{"content-length-range", 1, c.MaxBytes},
		map[string]string{"x-amz-algorithm": algo}, map[string]string{"x-amz-credential": fields["x-amz-credential"]}, map[string]string{"x-amz-date": stamp}}
	if cr.SessionToken != "" {
		fields["x-amz-security-token"] = cr.SessionToken
		conds = append(conds, map[string]string{"x-amz-security-token": cr.SessionToken})
	}
	if c.ContentType != "" {
		fields["Content-Type"] = c.ContentType
		conds = append(conds, map[string]string{"Content-Type": c.ContentType})
	}
	if c.SHA256 != "" {
		raw, _ := hex.DecodeString(c.SHA256)
		fields["x-amz-checksum-sha256"] = base64.StdEncoding.EncodeToString(raw)
		conds = append(conds, map[string]string{"x-amz-checksum-sha256": fields["x-amz-checksum-sha256"]})
	}
	doc, err := json.Marshal(map[string]any{"expiration": now.Add(ttl).Format(expireFm), "conditions": conds})
	if err != nil {
		return fail(err)
	}
	fields["policy"] = base64.StdEncoding.EncodeToString(doc)
	fields["x-amz-signature"] = hex.EncodeToString(mac(signingKey(cr.SecretAccessKey, now, s.ep.Region), []byte(fields["policy"])))
	return objectstore.Upload{Method: objectstore.MethodPost, URL: s.postURL(bucket), Fields: fields, Headers: map[string]string{}, VerifyAfter: c.SHA256 != ""}, nil
}

func (s *Store) postURL(bucket string) string {
	base := s.ep.URL
	if base == "" {
		base = "https://s3." + s.ep.Region + ".amazonaws.com"
	}
	u, _ := url.Parse(base)
	if s.ep.PathStyle {
		u.Path = "/" + bucket
	} else {
		u.Host, u.Path = bucket+"."+u.Host, "/"
	}
	return u.String()
}

func mac(key, msg []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return h.Sum(nil)
}

func signingKey(secret string, t time.Time, region string) []byte {
	k := mac([]byte("AWS4"+secret), []byte(t.Format("20060102")))
	for _, p := range []string{region, "s3", "aws4_request"} {
		k = mac(k, []byte(p))
	}
	return k
}
