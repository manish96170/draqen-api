package conformance

import (
	"fmt"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func listOSCases() []Case[ObjectStoreSubject] {
	return []Case[ObjectStoreSubject]{
		osCase("list pages in key order", func(x osx) {
			for i := 6; i >= 0; i-- {
				x.write(x.at(fmt.Sprintf("p/%02d", i)), "x", objectstore.PutOpts{})
			}
			x.write(x.at("q/1"), "x", objectstore.PutOpts{})
			var got []string
			after, pages := "", 0
			for {
				page, next, err := x.s.List(bg(), x.b, x.at("p/"), after, 3)
				noErr(x.t, err, "list")
				for _, in := range page {
					got = append(got, strings.TrimPrefix(in.Key, x.pre))
				}
				pages++
				if next == "" || pages > 10 {
					break
				}
				after = next
			}
			if strings.Join(got, ",") != "p/00,p/01,p/02,p/03,p/04,p/05,p/06" || pages != 3 {
				x.t.Errorf("listing %v in %d pages", got, pages)
			}
		}),
		osCase("list after and an empty prefix", func(x osx) {
			x.write(x.at("a"), "1", objectstore.PutOpts{})
			x.write(x.at("b"), "22", objectstore.PutOpts{})
			page, next, err := x.s.List(bg(), x.b, x.pre, x.at("a"), 10)
			if err != nil || next != "" || len(page) != 1 || page[0].Key != x.at("b") || page[0].Size != 2 {
				x.t.Errorf("after: %+v %q %v", page, next, err)
			}
			page, _, err = x.s.List(bg(), x.b, x.at("zzz/"), "", 10)
			if err != nil || len(page) != 0 {
				x.t.Errorf("empty prefix: %+v %v", page, err)
			}
		}),
		osCase("list rejects a bad limit", func(x osx) {
			for _, l := range []int{0, -1, objectstore.MaxListLimit + 1} {
				_, _, err := x.s.List(bg(), x.b, x.pre, "", l)
				kindIs(x.t, err, ports.KindInvalid)
			}
		}),
	}
}

func presignOSCases() []Case[ObjectStoreSubject] {
	return []Case[ObjectStoreSubject]{
		osCase("presigned get", func(x osx) {
			x.write(x.at("k"), "x", objectstore.PutOpts{})
			u, err := x.s.PresignGet(bg(), x.b, x.at("k"), time.Minute, objectstore.GetOpts{})
			if err != nil && ports.KindOf(err) == ports.KindUnsupported {
				x.t.Skipf("adapter is not configured to sign: %v", err)
			}
			if err != nil || !strings.HasPrefix(u, "http") {
				x.t.Fatalf("url %q %v", u, err)
			}
			for _, ttl := range []time.Duration{0, -time.Second, objectstore.MaxPresignTTL + time.Second} {
				_, err := x.s.PresignGet(bg(), x.b, x.at("k"), ttl, objectstore.GetOpts{})
				kindIs(x.t, err, ports.KindInvalid)
			}
			_, err = x.s.PresignGet(bg(), x.b, "../k", time.Minute, objectstore.GetOpts{})
			kindIs(x.t, err, ports.KindInvalid)
		}),
		osCase("presigned upload follows the capabilities", func(x osx) {
			up, err := x.s.PresignUpload(bg(), x.b, x.at("up"), time.Minute, objectstore.Constraints{MaxBytes: 10})
			if err != nil && ports.KindOf(err) == ports.KindUnsupported {
				x.t.Skipf("adapter is not configured to sign: %v", err)
			}
			noErr(x.t, err, "presign upload")
			caps := x.s.Caps()
			want := objectstore.MethodPutProxy
			if caps.Has(objectstore.CapPresignPost) {
				want = objectstore.MethodPost
			} else if caps.Has(objectstore.CapPresignPut) {
				want = objectstore.MethodPut
			}
			if up.Method != want || up.URL == "" || (want == objectstore.MethodPut && !up.VerifyAfter) {
				x.t.Errorf("upload %s verify=%v, want method %s", up.Method, up.VerifyAfter, want)
			}
			bad := []objectstore.Constraints{{}, {MaxBytes: -1}, {MaxBytes: 1, SHA256: "ABC"}}
			for _, c := range bad {
				_, err := x.s.PresignUpload(bg(), x.b, x.at("up"), time.Minute, c)
				kindIs(x.t, err, ports.KindInvalid)
			}
			_, err = x.s.PresignUpload(bg(), x.b, x.at("up"), 0, objectstore.Constraints{MaxBytes: 1})
			kindIs(x.t, err, ports.KindInvalid)
		}),
	}
}
