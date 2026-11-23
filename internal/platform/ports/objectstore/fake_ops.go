package objectstore

import (
	"bytes"
	"context"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func (f *Fake) check(ctx context.Context, op string, b Bucket, key string) error {
	if err := ctxErr(ctx, op); err != nil {
		return err
	}
	if err := ValidateBucket(b); err != nil {
		return err
	}
	return ValidateKey(key)
}

func (o *object) locked(now time.Time) bool { return o.info.RetainUntil.After(now) }

func (f *Fake) Get(ctx context.Context, b Bucket, key string, o GetOpts) (io.ReadCloser, Info, error) {
	if err := f.check(ctx, "Get", b, key); err != nil {
		return nil, Info{}, err
	}
	if err := f.checkGetOpts("Get", o); err != nil {
		return nil, Info{}, err
	}
	f.mu.Lock()
	obj, ok := f.objs[b][key]
	f.mu.Unlock()
	if !ok {
		return nil, Info{}, ports.NotFound("objectstore", "Get", "object")
	}
	data := obj.data
	if o.Range != nil {
		end := o.Range.End
		if end < 0 || end >= int64(len(data)) {
			end = int64(len(data)) - 1
		}
		if o.Range.Start > end {
			return nil, Info{}, bad("Get", "range not satisfiable")
		}
		data = data[o.Range.Start : end+1]
	}
	return io.NopCloser(bytes.NewReader(append([]byte(nil), data...))), obj.info, nil
}

func (f *Fake) checkGetOpts(op string, o GetOpts) error {
	if o.VersionID != "" {
		return ports.Unsupported("objectstore", op, "capability "+string(CapVersioning))
	}
	if o.Range != nil {
		if err := f.caps.Require("objectstore", op, CapRangeGet); err != nil {
			return err
		}
	}
	return ValidateRange(o.Range)
}

func (f *Fake) Head(ctx context.Context, b Bucket, key string) (Info, error) {
	if err := f.check(ctx, "Head", b, key); err != nil {
		return Info{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	obj, ok := f.objs[b][key]
	if !ok {
		return Info{}, ports.NotFound("objectstore", "Head", "object")
	}
	return obj.info, nil
}

func (f *Fake) Delete(ctx context.Context, b Bucket, key string) error {
	if err := f.check(ctx, "Delete", b, key); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if obj, ok := f.objs[b][key]; ok {
		if obj.locked(f.clk.Now()) {
			return &ports.Error{Kind: ports.KindConflict, Port: "objectstore", Op: "Delete", Detail: "object locked"}
		}
		delete(f.objs[b], key)
	}
	return nil
}

func (f *Fake) List(ctx context.Context, b Bucket, prefix, after string, limit int) ([]Info, string, error) {
	if err := ctxErr(ctx, "List"); err != nil {
		return nil, "", err
	}
	if err := ValidateBucket(b); err != nil {
		return nil, "", err
	}
	if limit < 1 || limit > MaxListLimit {
		return nil, "", bad("List", "limit out of range")
	}
	f.mu.Lock()
	var all []Info
	for k, o := range f.objs[b] {
		if strings.HasPrefix(k, prefix) && k > after {
			all = append(all, o.info)
		}
	}
	f.mu.Unlock()
	sort.Slice(all, func(i, j int) bool { return all[i].Key < all[j].Key })
	if len(all) <= limit {
		return all, "", nil
	}
	return all[:limit], all[limit-1].Key, nil
}
