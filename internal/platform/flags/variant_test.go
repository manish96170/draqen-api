package flags_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/flags"
)

func TestVariant(t *testing.T) {
	e, _, _ := setup(t,
		flags.Flag{Key: "v", Enabled: true, Rollout: 100, Payload: []byte(`{"v":1,"n":7}`)},
		flags.Flag{Key: "off", Rollout: 100, Payload: []byte(`{"n":1}`)},
		flags.Flag{Key: "bad", Enabled: true, Rollout: 100, Payload: []byte(`{"n":"x"}`)})
	var p struct{ N int }
	ctx := context.Background()
	if ok, err := e.Variant(ctx, "v", &p); !ok || err != nil || p.N != 7 {
		t.Fatalf("v: %v %v %+v", ok, err, p)
	}
	if ok, err := e.Variant(ctx, "off", &p); ok || err != nil {
		t.Fatalf("disabled: %v %v", ok, err)
	}
	if ok, err := e.Variant(ctx, "missing", &p); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	if ok, err := e.Variant(ctx, "bad", &p); !ok || err == nil {
		t.Fatalf("bad payload: %v %v", ok, err)
	}
	if _, err := e.Variant(ctx, "v", nil); err == nil {
		t.Fatal("nil destination")
	}
}
