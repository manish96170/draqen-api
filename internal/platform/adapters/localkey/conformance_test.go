package localkey

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

// The same cases run against localkey and keybox.Fake, the port's reference. The shared I49 keybox suite does not exist yet.
func boxes() map[string]func(*testing.T) keybox.Box {
	return map[string]func(*testing.T) keybox.Box{
		"localkey": func(t *testing.T) keybox.Box { return newFixture(t, "kek-a", "kek-b").box },
		"fake": func(t *testing.T) keybox.Box {
			f, err := keybox.NewFake("kek-a", "kek-b")
			if err != nil {
				t.Fatal(err)
			}
			return f
		},
	}
}

func want(t *testing.T, err error, k ports.Kind) {
	t.Helper()
	if ports.KindOf(err) != k {
		t.Fatalf("got %v, want %s", err, k)
	}
}

func cases() map[string]func(*testing.T, keybox.Box) {
	return map[string]func(*testing.T, keybox.Box){
		"round trip and rewrap": func(t *testing.T, b keybox.Box) {
			plain, w, err := b.GenerateDEK(bg, "kek-a", nil)
			if err != nil || len(plain) != keybox.DEKBytes || bytes.Contains(w, plain) {
				t.Fatalf("generate: %v", err)
			}
			if got, err := b.Unwrap(bg, "kek-a", w, nil); err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("unwrap: %v", err)
			}
			rew, err := b.Rewrap(bg, "kek-a", "kek-b", w, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := b.Unwrap(bg, "kek-b", rew, nil); err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("after rewrap: %v", err)
			}
			_, err = b.Unwrap(bg, "kek-a", rew, nil)
			want(t, err, ports.KindIntegrity)
		},
		"aad binds the tenant": func(t *testing.T, b keybox.Box) {
			aad := []byte(`{"purpose":"issue_key","v":1,"workspace_id":"w1"}`)
			plain, w, _ := b.GenerateDEK(bg, "kek-a", aad)
			for _, other := range [][]byte{[]byte(`{"purpose":"issue_key","v":1,"workspace_id":"w2"}`), nil, []byte("x")} {
				_, err := b.Unwrap(bg, "kek-a", w, other)
				want(t, err, ports.KindIntegrity)
				_, err = b.Rewrap(bg, "kek-a", "kek-b", w, other)
				want(t, err, ports.KindIntegrity)
			}
			rew, _ := b.Rewrap(bg, "kek-a", "kek-b", w, aad)
			if got, err := b.Unwrap(bg, "kek-b", rew, aad); err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("%v", err)
			}
			_, err := b.Unwrap(bg, "kek-b", rew, []byte("w2"))
			want(t, err, ports.KindIntegrity)
		},
		"nil equals empty": func(t *testing.T, b keybox.Box) {
			_, w, _ := b.GenerateDEK(bg, "kek-a", []byte{})
			if _, err := b.Unwrap(bg, "kek-a", w, nil); err != nil {
				t.Fatal(err)
			}
		},
	}
}

func moreCases() map[string]func(*testing.T, keybox.Box) {
	return map[string]func(*testing.T, keybox.Box){
		"bad inputs": func(t *testing.T, b keybox.Box) {
			_, w, _ := b.GenerateDEK(bg, "kek-a", nil)
			bad := append([]byte(nil), w...)
			bad[len(bad)-1] ^= 1
			for _, x := range [][]byte{bad, w[:5], nil} {
				_, err := b.Unwrap(bg, "kek-a", x, nil)
				want(t, err, ports.KindIntegrity)
			}
			_, _, err := b.GenerateDEK(bg, "nope", nil)
			want(t, err, ports.KindNotFound)
			_, err = b.Unwrap(bg, "nope", w, nil)
			want(t, err, ports.KindNotFound)
			_, err = b.Rewrap(bg, "kek-a", "nope", w, nil)
			want(t, err, ports.KindNotFound)
			for _, id := range []string{"", strings.Repeat("k", 513), "a\x00b", "a\nb"} {
				_, _, err = b.GenerateDEK(bg, id, nil)
				want(t, err, ports.KindInvalid)
			}
		},
		"cancelled context": func(t *testing.T, b keybox.Box) {
			ctx, cancel := context.WithCancel(bg)
			cancel()
			_, _, err := b.GenerateDEK(ctx, "kek-a", nil)
			if !errors.Is(err, ports.ErrTimeout) {
				t.Fatalf("%v", err)
			}
		},
		"distinct deks": func(t *testing.T, b keybox.Box) {
			p1, w1, _ := b.GenerateDEK(bg, "kek-a", nil)
			p2, w2, _ := b.GenerateDEK(bg, "kek-a", nil)
			if bytes.Equal(p1, p2) || bytes.Equal(w1, w2) {
				t.Fatal("repeated key or wrapping")
			}
		},
	}
}

func TestConformance(t *testing.T) {
	all := cases()
	for k, v := range moreCases() {
		all[k] = v
	}
	for bn, mk := range boxes() {
		for cn, c := range all {
			t.Run(bn+"/"+cn, func(t *testing.T) { c(t, mk(t)) })
		}
	}
}
