package tenantkms

import (
	"testing"
	"time"
)

func TestDataKeyCachedForTTLThenWiped(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	if _, err := r.svc.Seal(bg, p, "p", nil); err != nil {
		t.Fatal(err)
	}
	var held []byte
	for _, e := range r.svc.cache.m {
		held = e.key
	}
	if len(held) == 0 {
		t.Fatal("key not cached")
	}
	r.clk.Advance(MaxDEKTTL + time.Second)
	if _, err := r.svc.DataKey(bg, p, 1); err != nil {
		t.Fatal(err)
	}
	for _, b := range held {
		if b != 0 {
			t.Fatal("expired key not wiped")
		}
	}
}

func TestDataKeyIsACopy(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	_, _ = r.svc.Seal(bg, p, "p", nil)
	k1, _ := r.svc.DataKey(bg, p, 1)
	want := string(k1.Bytes)
	clear(k1.Bytes)
	k2, _ := r.svc.DataKey(bg, p, 1)
	if string(k2.Bytes) != want || len(want) != 32 {
		t.Fatal("mutating a returned key changed the cached key")
	}
}

func TestCacheBounded(t *testing.T) {
	var c dekCache
	now := time.Unix(0, 0)
	for i := range MaxCacheEntries + 50 {
		k := cacheKey(wsA, i+1, 1, sharedKEK)
		if err := c.put(k, wsA, []byte("k"), now.Add(time.Hour), now, 0); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.m) > MaxCacheEntries {
		t.Fatalf("cache grew to %d", len(c.m))
	}
}
