package objectstore

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

func (f *Fake) PresignGet(ctx context.Context, b Bucket, key string, ttl time.Duration, o GetOpts) (string, error) {
	if err := f.check(ctx, "PresignGet", b, key); err != nil {
		return "", err
	}
	if err := f.checkGetOpts("PresignGet", o); err != nil {
		return "", err
	}
	if err := ValidateTTL(ttl); err != nil {
		return "", err
	}
	return f.signedURL("get", b, key, ttl), nil
}

func (f *Fake) signedURL(op string, b Bucket, key string, ttl time.Duration) string {
	u := url.URL{Scheme: "https", Host: "objects.fake.invalid", Path: "/" + string(b) + "/" + key}
	q := url.Values{"op": {op}, "exp": {strconv.FormatInt(f.clk.Now().Add(ttl).Unix(), 10)}}
	u.RawQuery = q.Encode()
	return u.String()
}

func (f *Fake) PresignUpload(ctx context.Context, b Bucket, key string, ttl time.Duration, c Constraints) (Upload, error) {
	if err := f.check(ctx, "PresignUpload", b, key); err != nil {
		return Upload{}, err
	}
	if err := ValidateTTL(ttl); err != nil {
		return Upload{}, err
	}
	if err := ValidateConstraints(c); err != nil {
		return Upload{}, err
	}
	up := Upload{Fields: map[string]string{}, Headers: map[string]string{}}
	switch {
	case f.caps.Has(CapPresignPost):
		up.Method = MethodPost
		up.URL = f.signedURL("post", b, "", ttl)
		up.Fields["key"] = key
		up.Fields["content-length-max"] = strconv.FormatInt(c.MaxBytes, 10)
		if c.ContentType != "" {
			up.Fields["content-type"] = c.ContentType
		}
		if c.SHA256 != "" {
			up.Fields["sha256"] = c.SHA256
		}
	case f.caps.Has(CapPresignPut):
		up.Method = MethodPut
		up.URL = f.signedURL("put", b, key, ttl)
		up.VerifyAfter = true
		if c.ContentType != "" {
			up.Headers["content-type"] = c.ContentType
		}
	default:
		up.Method = MethodPutProxy
		up.URL = f.signedURL("proxy", b, key, ttl)
		up.VerifyAfter = true // the fake proxy carries only MaxBytes, so ContentType and SHA256 must be verified after upload
		up.Headers["x-max-bytes"] = strconv.FormatInt(c.MaxBytes, 10)
	}
	return up, nil
}
