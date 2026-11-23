package tenantkms

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

func TestContextEncodeCanonical(t *testing.T) {
	got, err := Context{WorkspaceID: wsA, Purpose: "pii", Gen: 3}.Encode()
	want := `{"purpose":"pii","v":3,"workspace_id":"` + wsA.String() + `"}`
	if err != nil || string(got) != want {
		t.Fatalf("%s %v", got, err)
	}
	bad := []Context{{uuid.Nil, "p", 1}, {wsA, "", 1}, {wsA, "p", 0}, {wsA, "p", -1}, {wsA, "A", 1}, {wsA, "a b", 1}, {wsA, "a\"b", 1}, {wsA, strings.Repeat("a", 65), 1}}
	for _, c := range bad {
		if b, err := c.Encode(); err == nil || b != nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestFailClosedConfigAndPlacement(t *testing.T) {
	box, _ := keybox.NewFake(sharedKEK)
	for name, c := range map[string]Config{
		"empty": {}, "no store": {Box: box}, "no box": {Store: &MemStore{}},
		"negative ttl": {Box: box, Store: &MemStore{}, TTL: -1}, "huge ttl": {Box: box, Store: &MemStore{}, TTL: time.Hour},
	} {
		if _, err := New(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	r := newRig(t)
	cases := map[string]func(*testing.T) error{
		"nil ws": func(*testing.T) error { _, err := r.svc.Seal(bg, place(uuid.Nil), "p", nil); return err },
		"empty mode": func(*testing.T) error {
			p := place(wsA)
			p.KMSMode = ""
			_, err := r.svc.Seal(bg, p, "p", nil)
			return err
		},
		"cmk no ref": func(*testing.T) error {
			p := place(wsA)
			p.KMSMode = "company_cmk"
			_, err := r.svc.Seal(bg, p, "p", nil)
			return err
		},
		"reserved":     func(*testing.T) error { _, err := r.svc.Seal(bg, place(wsA), ReservedPurpose, nil); return err },
		"bad purpose":  func(*testing.T) error { _, err := r.svc.Seal(bg, place(wsA), "", nil); return err },
		"shred nil ws": func(*testing.T) error { return r.svc.Shred(bg, place(uuid.Nil)) },
	}
	for name, f := range cases {
		if f(t) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	noShared, _ := New(Config{Box: box, Store: &MemStore{}})
	if _, err := noShared.Seal(bg, place(wsA), "p", nil); err == nil {
		t.Error("shared mode without SharedKEK accepted")
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if _, err := r.svc.Seal(ctx, place(wsA), "p", nil); err == nil {
		t.Error("canceled context accepted")
	}
}

func TestLockWaiterHonoursItsContext(t *testing.T) {
	r := newRig(t)
	r.svc.sem <- struct{}{}
	ctx, cancel := context.WithTimeout(bg, 20*time.Millisecond)
	defer cancel()
	if _, err := r.svc.Seal(ctx, place(wsA), "p", nil); !errors.Is(err, ports.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}

type leakBox struct {
	keybox.Box
	marker string
}

func (b leakBox) GenerateDEK(context.Context, string, []byte) ([]byte, []byte, error) {
	return nil, nil, errors.New(b.marker)
}

func (b leakBox) Unwrap(context.Context, string, []byte, []byte) ([]byte, error) {
	return nil, errors.New(b.marker)
}

func TestNoSecretsInOutput(t *testing.T) {
	const marker = "SECRET-MARKER-9f3"
	box, _ := keybox.NewFake(sharedKEK)
	bad, _ := New(Config{Box: leakBox{box, marker}, Store: &MemStore{}, SharedKEK: sharedKEK})
	_, err := bad.Seal(bg, place(wsA), "p", nil)
	if err == nil || strings.Contains(err.Error(), marker) || strings.Contains(fmt.Sprintf("%+v %#v", err, err), marker) {
		t.Fatalf("foreign text leaked: %v", err)
	}
	r := newRig(t)
	_, _ = r.svc.Seal(bg, place(wsA), "p", nil)
	k, _ := r.svc.DataKey(bg, place(wsA), 1)
	raw := string(k.Bytes)
	for _, out := range []string{fmt.Sprintf("%v %+v %#v %s %x %q %d", k, k, k, k, k, k, k), fmt.Sprint(&k), fmt.Sprintf("%v", r.box)} {
		if strings.Contains(out, raw) || strings.Contains(out, hex.EncodeToString(k.Bytes)) {
			t.Fatalf("key leaked: %s", out)
		}
	}
	_, err = r.svc.Open(bg, place(wsB), "p", Sealed{WorkspaceID: wsA, Purpose: "p", Gen: 1, Data: []byte(marker + marker + marker)})
	if err == nil || strings.Contains(err.Error(), marker) {
		t.Fatalf("data in error: %v", err)
	}
}
