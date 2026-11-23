package objectstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func (f *Fake) Put(ctx context.Context, b Bucket, key string, r io.Reader, o PutOpts) (Info, error) {
	if err := f.check(ctx, "Put", b, key); err != nil {
		return Info{}, err
	}
	if r == nil {
		return Info{}, bad("Put", "nil reader")
	}
	if o.IfNoneMatch {
		if err := f.caps.Require("objectstore", "Put", CapConditionalPut); err != nil {
			return Info{}, err
		}
	}
	if o.SSE != "" {
		if err := f.caps.Require("objectstore", "Put", CapServerSideEncryption); err != nil {
			return Info{}, err
		}
	}
	now := f.clk.Now()
	if !o.RetainUntil.IsZero() {
		if err := f.caps.Require("objectstore", "Put", CapObjectLock); err != nil {
			return Info{}, err
		}
		if !o.RetainUntil.After(now) {
			return Info{}, bad("Put", "RetainUntil must be in the future")
		}
	}
	data, err := io.ReadAll(io.LimitReader(r, maxFakeObject+1))
	if err != nil {
		return Info{}, &ports.Error{Kind: ports.KindUnavailable, Port: "objectstore", Op: "Put", Cause: err}
	}
	if len(data) > maxFakeObject {
		return Info{}, &ports.Error{Kind: ports.KindLimit, Port: "objectstore", Op: "Put", Detail: "object too large"}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if old, ok := f.objs[b][key]; ok {
		if o.IfNoneMatch {
			return Info{}, &ports.Error{Kind: ports.KindConflict, Port: "objectstore", Op: "Put", Detail: "key exists"}
		}
		if old.locked(now) {
			return Info{}, &ports.Error{Kind: ports.KindConflict, Port: "objectstore", Op: "Put", Detail: "object locked"}
		}
	}
	sum := sha256.Sum256(data)
	info := Info{Bucket: b, Key: key, Size: int64(len(data)), ContentType: o.ContentType, ETag: hex.EncodeToString(sum[:16]),
		ModTime: now, RetainUntil: o.RetainUntil}
	f.objs[b][key] = &object{info: info, data: data}
	return info, nil
}
