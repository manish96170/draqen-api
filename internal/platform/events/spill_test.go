package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// payloadExact builds a payload whose encoded size is exactly size bytes from strings below the 16 KB truncation limit.
func payloadExact(t *testing.T, size int) map[string]any {
	t.Helper()
	p := map[string]any{"v": 1, "z": ""}
	for i := 0; i < size/10000; i++ {
		p[fmt.Sprintf("k%03d", i)] = strings.Repeat("x", 10000)
	}
	raw, _ := encode(p)
	p["z"] = strings.Repeat("x", size-len(raw))
	if raw, _ = encode(p); len(raw) != size {
		t.Fatalf("built %d, want %d", len(raw), size)
	}
	return p
}

func TestPayloadSizeBoundaries(t *testing.T) {
	cases := []struct {
		name  string
		size  int
		spill bool
	}{{"payload with envelope room stays inline", MaxPayloadBytes - 4096, false}, {"exactly 200 KB payload spills (envelope would exceed)", MaxPayloadBytes, true}, {"one byte over spills", MaxPayloadBytes + 1, true}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake, _ := objectstore.NewFake(clock.Fake(at0), objectstore.FullCaps())
			p := payloadExact(t, c.size)
			r := &rec{}
			ctx := ctxFor(ws1, Deps{Catalogue: cat, Store: fake})
			u := Begin(ctx, r, UnitOpts{})
			e := evt("issue.created", newID())
			e.Payload = p
			if err := u.Emit(ctx, e); err != nil {
				t.Fatal(err)
			}
			_, _ = u.Seal(ctx)
			row := r.of("outbox")[0].Args
			if got := row[11] != nil; got != c.spill {
				t.Fatalf("payload_ref set=%v", got)
			}
			if c.spill {
				key := row[11].(string)
				rc, info, err := fake.Get(context.Background(), objectstore.Files, key, objectstore.GetOpts{})
				if err != nil || info.Size != int64(c.size) {
					t.Fatalf("stored %v %v", info, err)
				}
				body, _ := io.ReadAll(rc)
				if len(body) != c.size || len(row[10].(string)) > 1000 {
					t.Fatal("spilled body or envelope size wrong")
				}
			}
		})
	}
}

func TestSpillWithoutStoreOrOnStoreFailureFailsClosed(t *testing.T) {
	big := map[string]any{"v": 1}
	for i := 0; i < 30; i++ {
		big["k"+string(rune('a'+i))] = strings.Repeat("y", 10000)
	}
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	e := evt("issue.created", newID())
	e.Payload = big
	if err := u.Emit(ctx, e); !errors.Is(err, ErrSpillUnavailable) {
		t.Fatalf("%v", err)
	}
	fake, _ := objectstore.NewFake(clock.Fake(at0), objectstore.FullCaps())
	ctx = ctxFor(ws1, Deps{Catalogue: cat, Store: failing{fake}})
	u = Begin(ctx, &rec{}, UnitOpts{})
	if err := u.Emit(ctx, e); err == nil || strings.Contains(err.Error(), "store-secret") {
		t.Fatalf("store failure must surface without its text: %v", err)
	}
	if _, err := u.Seal(ctx); !errors.Is(err, ErrNothingStaged) {
		t.Fatal("nothing may be staged")
	}
}

type failing struct{ objectstore.Store }

func (failing) Put(context.Context, objectstore.Bucket, string, io.Reader, objectstore.PutOpts) (objectstore.Info, error) {
	return objectstore.Info{}, errors.New("store-secret")
}

func TestTextTruncation(t *testing.T) {
	long := strings.Repeat("é", 9000) // 18000 bytes, cut must land on a rune boundary
	exact := strings.Repeat("a", MaxTextBytes)
	raw, err := preparePayload(map[string]any{"v": 1, "body": map[string]any{"text": long}, "list": []any{exact + "b"}, "ok": exact})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	body := got["body"].(map[string]any)
	if s := body["text"].(string); len(s) > MaxTextBytes || !utf8.ValidString(s) || body["text_truncated"] != true {
		t.Fatalf("len %d truncated=%v", len(body["text"].(string)), body["text_truncated"])
	}
	if got["ok"].(string) != exact || got["text_truncated"] != nil {
		t.Fatal("a string of exactly 16 KB must stay intact")
	}
	if len(got["list"].([]any)[0].(string)) != MaxTextBytes {
		t.Fatal("array element not truncated")
	}
}
