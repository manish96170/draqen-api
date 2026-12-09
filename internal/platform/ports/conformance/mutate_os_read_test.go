package conformance

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type osMut struct {
	m    *mutOS
	want []string
}

func osReadMutations() map[string]osMut {
	return map[string]osMut{
		"range ignored": {&mutOS{get: func(n os, c context.Context, b bk, k string, o objectstore.GetOpts) (io.ReadCloser, info, error) {
			o.Range = nil
			return n.Get(c, b, k, o)
		}}, []string{"range get"}},
		"bad range accepted": {&mutOS{get: func(n os, c context.Context, b bk, k string, o objectstore.GetOpts) (io.ReadCloser, info, error) {
			if o.Range != nil && ports.KindOf(objectstore.ValidateRange(o.Range)) != "" {
				o.Range = nil
			}
			return n.Get(c, b, k, o)
		}}, []string{"invalid ranges"}},
		"head of a missing key succeeds": {&mutOS{head: func(n os, c context.Context, b bk, k string) (info, error) {
			in, err := n.Head(c, b, k)
			if ports.KindOf(err) == ports.KindNotFound {
				return in, nil
			}
			return in, err
		}}, []string{"missing and delete"}},
		"missing key reported as unavailable": {&mutOS{head: func(n os, c context.Context, b bk, k string) (info, error) {
			in, err := n.Head(c, b, k)
			if ports.KindOf(err) == ports.KindNotFound {
				err = ports.ErrUnavailable
			}
			return in, err
		}}, []string{"missing and delete"}},
		"delete of an absent key fails": {&mutOS{del: func(n os, c context.Context, b bk, k string) error {
			if _, err := n.Head(c, b, k); err != nil {
				return err
			}
			return n.Delete(c, b, k)
		}}, []string{"missing and delete"}},
		"delete ignores the lock": {&mutOS{del: func(n os, c context.Context, b bk, k string) error {
			if err := n.Delete(c, b, k); ports.KindOf(err) == ports.KindConflict {
				return nil
			}
			return nil
		}}, []string{"object lock blocks overwrite and delete until the date"}},
		"delete does nothing": {&mutOS{del: func(n os, c context.Context, b bk, k string) error { return nil }}, []string{"missing and delete"}},
	}
}

func osListPresignCapMutations() map[string]osMut {
	noLock := func(n os) ports.Caps {
		return ports.NewCaps([]ports.Cap{objectstore.CapConditionalPut, objectstore.CapRangeGet}, nil)
	}
	return map[string]osMut{
		"list ignores after": {&mutOS{list: func(n os, c context.Context, b bk, p, a string, l int) ([]info, string, error) {
			return n.List(c, b, p, "", l)
		}}, []string{"list after and an empty prefix", "list pages in key order"}},
		"list never continues": {&mutOS{list: func(n os, c context.Context, b bk, p, a string, l int) ([]info, string, error) {
			page, _, err := n.List(c, b, p, a, l)
			return page, "", err
		}}, []string{"list pages in key order"}},
		"list limit unchecked": {&mutOS{list: func(n os, c context.Context, b bk, p, a string, l int) ([]info, string, error) {
			return n.List(c, b, p, a, max(1, min(l, objectstore.MaxListLimit)))
		}}, []string{"list rejects a bad limit"}},
		"upload method always post": {&mutOS{up: func(n os, c context.Context, b bk, k string, ttl time.Duration, cs objectstore.Constraints) (objectstore.Upload, error) {
			u, err := n.PresignUpload(c, b, k, ttl, cs)
			u.Method = objectstore.MethodPost
			return u, err
		}}, []string{"presigned upload follows the capabilities"}},
		"upload constraints unchecked": {&mutOS{up: func(n os, c context.Context, b bk, k string, ttl time.Duration, cs objectstore.Constraints) (objectstore.Upload, error) {
			cs.MaxBytes = max(cs.MaxBytes, 1)
			cs.SHA256 = ""
			return n.PresignUpload(c, b, k, max(ttl, time.Minute), cs)
		}}, []string{"presigned upload follows the capabilities"}},
		"lock is declared but not enforced": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			o.RetainUntil = time.Time{}
			return n.Put(c, b, k, r, o)
		}, caps: noLock}, []string{"retention is refused without the capability and stores nothing"}},
		"capability hidden": {&mutOS{caps: func(n os) ports.Caps { return ports.NewCaps(nil, nil) }},
			[]string{"conditional put is refused without the capability"}},
		"unknown capability declared": {&mutOS{caps: func(n os) ports.Caps { return ports.NewCaps([]ports.Cap{"made_up"}, nil) }},
			[]string{"provider caps and probe"}},
		"probe fails": {&mutOS{probe: func(n os) error { return errors.New("down") }}, []string{"provider caps and probe"}},
	}
}

func TestMutationObjectStoreReads(t *testing.T) {
	cases := osReadMutations()
	for k, v := range osListPresignCapMutations() {
		cases[k] = v
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { checkOS(t, tc.m, allOSCaps, tc.want...) })
	}
}
