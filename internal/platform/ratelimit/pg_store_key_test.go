package ratelimit

import (
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestBucketKeyEncodingIsInjectiveAndWorkspaceInclusive(t *testing.T) {
	a, b := uuid.MustParse("00000000-0000-4000-8000-00000000000a"), uuid.MustParse("00000000-0000-4000-8000-00000000000b")
	keys := []BucketKey{{a, "user", "u", "requests"}, {b, "user", "u", "requests"}, {uuid.Nil, "user", "u", "requests"},
		{uuid.Nil, "user", "w:" + a.String() + ":u", "requests"}, {a, "user", "", "requests"}, {uuid.Nil, "user", "", "requests"}, {a, "ip", "u", "requests"}, {a, "user", "u", "complexity"}}
	seen, locks := map[string]BucketKey{}, map[int64]BucketKey{}
	for _, k := range keys {
		id := string(k.Kind) + "|" + k.subjectID() + "|" + k.Dim
		if o, dup := seen[id]; dup {
			t.Errorf("%+v and %+v share the stored key %q", k, o, id)
		}
		if o, dup := locks[k.lockID()]; dup {
			t.Errorf("%+v and %+v share the lock %d", k, o, k.lockID())
		}
		seen[id], locks[k.lockID()] = k, k
	}
	if g := (BucketKey{uuid.Nil, "ip", "1.2.3.4", "requests"}).subjectID(); g != "g:1.2.3.4" {
		t.Errorf("global subject id %q", g)
	}
	if n := len((BucketKey{a, "user", strings.Repeat("x", maxRawID), "d"}).subjectID()); n != 256 {
		t.Errorf("the longest id encodes to %d characters, the definer allows 256", n)
	}
}

func TestDeltaValidation(t *testing.T) {
	k := BucketKey{uuid.Nil, "user", "u", "requests"}
	ok := Delta{Key: k, Cost: -5, Capacity: 10}
	if err := ok.valid(); err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]Delta{"nan": {Key: k, Cost: math.NaN(), Capacity: 1}, "inf": {Key: k, Cost: math.Inf(1), Capacity: 1}, "no capacity": {Key: k},
		"kind": {Key: BucketKey{uuid.Nil, "x", "u", "d"}, Capacity: 1}, "no dim": {Key: BucketKey{uuid.Nil, "user", "u", ""}, Capacity: 1}} {
		if d.valid() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
