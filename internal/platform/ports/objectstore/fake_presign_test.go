package objectstore

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestPresignUploadFallsBackByCapability(t *testing.T) {
	c := Constraints{MaxBytes: 1000, ContentType: "image/png", SHA256: strings.Repeat("a", 64)}
	cases := []struct {
		name   string
		flags  []ports.Cap
		method string
		verify bool
	}{
		{"post", []ports.Cap{CapPresignPost, CapPresignPut}, MethodPost, false},
		{"put", []ports.Cap{CapPresignPut}, MethodPut, true},
		{"proxy", nil, MethodPutProxy, true},
	}
	for _, tc := range cases {
		f, _ := newFake(t, ports.NewCaps(tc.flags, nil))
		up, err := f.PresignUpload(context.Background(), Files, "k", time.Minute, c)
		if err != nil || up.Method != tc.method || up.VerifyAfter != tc.verify || up.URL == "" {
			t.Errorf("%s: %+v %v", tc.name, up, err)
		}
		if tc.method == MethodPost && (up.Fields["content-length-max"] != "1000" || up.Fields["key"] != "k") {
			t.Errorf("post fields %v", up.Fields)
		}
	}
}

func TestPresignRulesAreEnforced(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	ctx := context.Background()
	for _, ttl := range []time.Duration{0, -time.Second, MaxPresignTTL + time.Second} {
		if _, err := f.PresignGet(ctx, Files, "k", ttl, GetOpts{}); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("get ttl %v accepted", ttl)
		}
		if _, err := f.PresignUpload(ctx, Files, "k", ttl, Constraints{MaxBytes: 1}); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("upload ttl %v accepted", ttl)
		}
	}
	for _, c := range []Constraints{{}, {MaxBytes: -1}, {MaxBytes: 1, SHA256: "abc"}, {MaxBytes: 1, SHA256: strings.Repeat("A", 64)}} {
		if _, err := f.PresignUpload(ctx, Files, "k", time.Minute, c); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%+v accepted", c)
		}
	}
	if _, err := f.PresignGet(ctx, Files, "../k", time.Minute, GetOpts{}); !errors.Is(err, ports.ErrInvalid) {
		t.Errorf("bad key accepted: %v", err)
	}
	if _, err := f.PresignGet(ctx, Files, "k", time.Minute, GetOpts{VersionID: "v"}); !errors.Is(err, ports.ErrUnsupported) {
		t.Errorf("version: %v", err)
	}
}

func TestPresignGetIsDeterministicAndExpires(t *testing.T) {
	f, clk := newFake(t, FullCaps())
	u1, _ := f.PresignGet(context.Background(), Files, "a b", time.Hour, GetOpts{})
	u2, _ := f.PresignGet(context.Background(), Files, "a b", time.Hour, GetOpts{})
	if u1 != u2 || !strings.Contains(u1, "exp="+strconv.FormatInt(t0.Add(time.Hour).Unix(), 10)) || !strings.Contains(u1, "a%20b") {
		t.Fatalf("url %q", u1)
	}
	clk.Advance(time.Minute)
	if u3, _ := f.PresignGet(context.Background(), Files, "a b", time.Hour, GetOpts{}); u3 == u1 {
		t.Fatal("expiry must follow the clock")
	}
}

func TestConcurrentUseIsRaceFree(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k := fmt.Sprintf("k/%d", i)
			ctx := context.Background()
			_, _ = f.Put(ctx, Files, k, strings.NewReader("x"), PutOpts{})
			_, _, _ = f.List(ctx, Files, "k/", "", 10)
			_, _ = f.Head(ctx, Files, k)
			_, _ = f.PresignGet(ctx, Files, k, time.Minute, GetOpts{})
			_ = f.Delete(ctx, Files, k)
			f.Caps().Flags["junk"] = true
		}()
	}
	wg.Wait()
	if f.Caps().Has("junk") {
		t.Fatal("Caps must be a copy")
	}
}

func TestPutTooLargeAndFormattingRedacts(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	put(t, f, Files, "k", "sensitive-body", PutOpts{})
	if s := fmt.Sprintf("%v %+v %#v", f, f, f); strings.Contains(s, "sensitive") {
		t.Fatalf("content printed: %s", s)
	}
	big := strings.NewReader(strings.Repeat("x", maxFakeObject+1))
	if _, err := f.Put(context.Background(), Files, "big", big, PutOpts{}); !errors.Is(err, ports.ErrLimit) {
		t.Fatalf("oversize: %v", err)
	}
}
