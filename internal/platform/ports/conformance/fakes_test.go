package conformance

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/aiprov"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func fakeStore(t T, flags ...ports.Cap) ObjectStoreSubject {
	clk := clock.Fake(t0)
	f, err := objectstore.NewFake(clk, ports.NewCaps(flags, nil))
	if err != nil {
		t.Fatalf("%v", err)
	}
	return ObjectStoreSubject{Store: f, Now: clk.Now, Advance: clk.Advance}
}

func TestObjectStoreFakeAllCaps(t *testing.T) {
	RunObjectStore(t, func(t T) ObjectStoreSubject {
		return fakeStore(t, objectstore.CapConditionalPut, objectstore.CapObjectLock, objectstore.CapRangeGet, objectstore.CapServerSideEncryption,
			objectstore.CapPresignPut)
	})
}

func TestObjectStoreFakePost(t *testing.T) {
	RunObjectStore(t, func(t T) ObjectStoreSubject { return fakeStore(t, objectstore.CapPresignPost) })
}

func TestObjectStoreFakeNoCaps(t *testing.T) {
	RunObjectStore(t, func(t T) ObjectStoreSubject { return fakeStore(t) })
}

func TestKeyboxFake(t *testing.T) {
	RunKeybox(t, func(t T) KeyboxSubject {
		f, err := keybox.NewFake("kek-a", "kek-b")
		if err != nil {
			t.Fatalf("%v", err)
		}
		return KeyboxSubject{Box: f, KEKA: "kek-a", KEKB: "kek-b"}
	})
}

func TestPushFanFake(t *testing.T) {
	for name, caps := range map[string]ports.Caps{
		"push":    pushfan.DefaultCaps(),
		"limited": ports.NewCaps([]ports.Cap{pushfan.CapPush}, map[ports.Cap]int64{pushfan.CapMaxConns: 2}),
		"off":     ports.NewCaps(nil, nil),
	} {
		t.Run(name, func(t *testing.T) {
			RunPushFan(t, func(t T) PushFanSubject {
				f, err := pushfan.NewFake(caps, 8)
				if err != nil {
					t.Fatalf("%v", err)
				}
				return PushFanSubject{Hub: f}
			})
		})
	}
}

func TestAIProvFake(t *testing.T) {
	RunAIProv(t, func(t T) AIProvSubject {
		f, err := aiprov.NewFake(8)
		if err != nil {
			t.Fatalf("%v", err)
		}
		return AIProvSubject{Provider: f}
	})
}
