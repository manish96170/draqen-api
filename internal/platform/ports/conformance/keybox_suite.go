package conformance

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

// KeyboxSubject is what a keybox factory returns: the box, two existing KEK ids, and optionally an id that does not exist (default
// "conformance-missing-kek").
type KeyboxSubject struct {
	Box     keybox.Box
	KEKA    string
	KEKB    string
	Missing string
}

// RunKeybox runs the Keybox suite (portability.md 3.7) against the adapter the factory builds.
func RunKeybox(t *testing.T, f Factory[KeyboxSubject]) {
	t.Helper()
	execute(tRunner{t}, f, func(s KeyboxSubject) ports.Caps { return s.Box.Caps() }, keyboxCases())
}

func kbCase(name string, fn func(t T, s KeyboxSubject)) Case[KeyboxSubject] {
	return Case[KeyboxSubject]{Name: name, Run: func(t T, s KeyboxSubject) {
		if s.Missing == "" {
			s.Missing = "conformance-missing-kek"
		}
		fn(t, s)
	}}
}

func keyboxCases() []Case[KeyboxSubject] {
	return append(keyboxCoreCases(), keyboxEdgeCases()...)
}

func keyboxCoreCases() []Case[KeyboxSubject] {
	return []Case[KeyboxSubject]{
		kbCase("provider caps and probe", func(t T, s KeyboxSubject) { probeAndCaps(t, s.Box, keybox.KnownCaps(), nil) }),
		kbCase("round trip and rewrap", func(t T, s KeyboxSubject) {
			plain, w, err := s.Box.GenerateDEK(bg(), s.KEKA, nil)
			noErr(t, err, "generate")
			if len(plain) != keybox.DEKBytes || bytes.Contains(w, plain) {
				t.Fatalf("plain key is %d bytes or appears in the wrapped bytes", len(plain))
			}
			got, err := s.Box.Unwrap(bg(), s.KEKA, w, nil)
			if err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("unwrap: %v", err)
			}
			rew, err := s.Box.Rewrap(bg(), s.KEKA, s.KEKB, w, nil)
			noErr(t, err, "rewrap")
			got, err = s.Box.Unwrap(bg(), s.KEKB, rew, nil)
			if err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("unwrap after rewrap: %v", err)
			}
			_, err = s.Box.Unwrap(bg(), s.KEKA, rew, nil)
			kindIs(t, err, ports.KindIntegrity)
			_, err = s.Box.Unwrap(bg(), s.KEKB, w, nil)
			kindIs(t, err, ports.KindIntegrity)
		}),
		kbCase("aad binds the tenant", func(t T, s KeyboxSubject) {
			aad := []byte(`{"purpose":"issue_key","v":1,"workspace_id":"w1"}`)
			plain, w, err := s.Box.GenerateDEK(bg(), s.KEKA, aad)
			noErr(t, err, "generate")
			for _, other := range [][]byte{[]byte(`{"purpose":"issue_key","v":1,"workspace_id":"w2"}`), nil, []byte("x")} {
				_, err := s.Box.Unwrap(bg(), s.KEKA, w, other)
				kindIs(t, err, ports.KindIntegrity)
				_, err = s.Box.Rewrap(bg(), s.KEKA, s.KEKB, w, other)
				kindIs(t, err, ports.KindIntegrity)
			}
			rew, err := s.Box.Rewrap(bg(), s.KEKA, s.KEKB, w, aad)
			noErr(t, err, "rewrap with the right aad")
			if got, err := s.Box.Unwrap(bg(), s.KEKB, rew, aad); err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("unwrap after rewrap: %v", err)
			}
			_, err = s.Box.Unwrap(bg(), s.KEKB, rew, []byte("w2"))
			kindIs(t, err, ports.KindIntegrity)
		}),
		kbCase("nil aad equals empty aad", func(t T, s KeyboxSubject) {
			_, w, err := s.Box.GenerateDEK(bg(), s.KEKA, []byte{})
			noErr(t, err, "generate")
			_, err = s.Box.Unwrap(bg(), s.KEKA, w, nil)
			noErr(t, err, "unwrap with nil aad")
		}),
	}
}

func keyboxEdgeCases() []Case[KeyboxSubject] {
	return []Case[KeyboxSubject]{
		kbCase("tampered and foreign wrapped bytes", func(t T, s KeyboxSubject) {
			_, w, _ := s.Box.GenerateDEK(bg(), s.KEKA, nil)
			bad := append([]byte(nil), w...)
			bad[len(bad)-1] ^= 1
			for _, x := range [][]byte{bad, w[:5], nil, []byte("not a wrapped key at all")} {
				_, err := s.Box.Unwrap(bg(), s.KEKA, x, nil)
				kindIs(t, err, ports.KindIntegrity)
			}
		}),
		kbCase("unknown and invalid kek ids", func(t T, s KeyboxSubject) {
			_, w, _ := s.Box.GenerateDEK(bg(), s.KEKA, nil)
			_, _, err := s.Box.GenerateDEK(bg(), s.Missing, nil)
			kindIs(t, err, ports.KindNotFound)
			_, err = s.Box.Unwrap(bg(), s.Missing, w, nil)
			kindIs(t, err, ports.KindNotFound)
			_, err = s.Box.Rewrap(bg(), s.KEKA, s.Missing, w, nil)
			kindIs(t, err, ports.KindNotFound)
			for _, id := range []string{"", strings.Repeat("k", keybox.MaxKEKIDBytes+1), "a\x00b", "a\nb"} {
				_, _, err = s.Box.GenerateDEK(bg(), id, nil)
				kindIs(t, err, ports.KindInvalid)
			}
		}),
		kbCase("cancelled context", func(t T, s KeyboxSubject) {
			_, w, _ := s.Box.GenerateDEK(bg(), s.KEKA, nil)
			ctx, cancel := context.WithCancel(bg())
			cancel()
			_, _, err := s.Box.GenerateDEK(ctx, s.KEKA, nil)
			kindIs(t, err, ports.KindTimeout)
			_, err = s.Box.Unwrap(ctx, s.KEKA, w, nil)
			kindIs(t, err, ports.KindTimeout)
			_, err = s.Box.Rewrap(ctx, s.KEKA, s.KEKB, w, nil)
			kindIs(t, err, ports.KindTimeout)
		}),
		kbCase("keys are fresh and results are copies", func(t T, s KeyboxSubject) {
			p1, w1, _ := s.Box.GenerateDEK(bg(), s.KEKA, nil)
			p2, w2, _ := s.Box.GenerateDEK(bg(), s.KEKA, nil)
			if bytes.Equal(p1, p2) || bytes.Equal(w1, w2) {
				t.Fatalf("a key or wrapping repeated")
			}
			got, _ := s.Box.Unwrap(bg(), s.KEKA, w1, nil)
			clear(got)
			again, err := s.Box.Unwrap(bg(), s.KEKA, w1, nil)
			if err != nil || !bytes.Equal(again, p1) {
				t.Fatalf("zeroing a result changed the next unwrap: %v", err)
			}
		}),
	}
}
