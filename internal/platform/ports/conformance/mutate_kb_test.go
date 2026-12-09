package conformance

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

type kbx = keybox.Box

// mutKB wraps a good box and replaces one behaviour.
type mutKB struct {
	kbx
	gen   func(n kbx, c context.Context, kek string, aad []byte) ([]byte, []byte, error)
	unw   func(n kbx, c context.Context, kek string, w, aad []byte) ([]byte, error)
	rew   func(n kbx, c context.Context, from, to string, w, aad []byte) ([]byte, error)
	probe func() error
}

func (m *mutKB) GenerateDEK(c context.Context, kek string, aad []byte) ([]byte, []byte, error) {
	if m.gen != nil {
		return m.gen(m.kbx, c, kek, aad)
	}
	return m.kbx.GenerateDEK(c, kek, aad)
}

func (m *mutKB) Unwrap(c context.Context, kek string, w, aad []byte) ([]byte, error) {
	if m.unw != nil {
		return m.unw(m.kbx, c, kek, w, aad)
	}
	return m.kbx.Unwrap(c, kek, w, aad)
}

func (m *mutKB) Rewrap(c context.Context, from, to string, w, aad []byte) ([]byte, error) {
	if m.rew != nil {
		return m.rew(m.kbx, c, from, to, w, aad)
	}
	return m.kbx.Rewrap(c, from, to, w, aad)
}

func (m *mutKB) Probe(c context.Context) error {
	if m.probe != nil {
		return m.probe()
	}
	return m.kbx.Probe(c)
}

type kbMut struct {
	m    *mutKB
	want []string
}

func kbWrapMutations() map[string]kbMut {
	return map[string]kbMut{
		"aad dropped": {&mutKB{
			gen: func(n kbx, c context.Context, k string, _ []byte) ([]byte, []byte, error) {
				return n.GenerateDEK(c, k, nil)
			},
			unw: func(n kbx, c context.Context, k string, w, _ []byte) ([]byte, error) { return n.Unwrap(c, k, w, nil) },
			rew: func(n kbx, c context.Context, f, to string, w, _ []byte) ([]byte, error) {
				return n.Rewrap(c, f, to, w, nil)
			},
		}, []string{"aad binds the tenant"}},
		"rewrap keeps the old kek": {&mutKB{rew: func(n kbx, c context.Context, f, to string, w, a []byte) ([]byte, error) {
			return w, nil
		}}, []string{"round trip and rewrap"}},
		"wrapped bytes are the plain key": {&mutKB{gen: func(n kbx, c context.Context, k string, a []byte) ([]byte, []byte, error) {
			p, _, err := n.GenerateDEK(c, k, a)
			return p, p, err
		}}, []string{"round trip and rewrap"}},
		"tampering is unavailable": {&mutKB{unw: func(n kbx, c context.Context, k string, w, a []byte) ([]byte, error) {
			p, err := n.Unwrap(c, k, w, a)
			if ports.KindOf(err) == ports.KindIntegrity {
				err = ports.ErrUnavailable
			}
			return p, err
		}}, []string{"tampered and foreign wrapped bytes"}},
		"unknown kek reported as integrity": {&mutKB{unw: func(n kbx, c context.Context, k string, w, a []byte) ([]byte, error) {
			p, err := n.Unwrap(c, k, w, a)
			if ports.KindOf(err) == ports.KindNotFound {
				err = ports.ErrIntegrity
			}
			return p, err
		}}, []string{"unknown and invalid kek ids"}},
		"empty kek id means kek a": {&mutKB{gen: func(n kbx, c context.Context, k string, a []byte) ([]byte, []byte, error) {
			if k == "" {
				k = "kek-a"
			}
			return n.GenerateDEK(c, k, a)
		}}, []string{"unknown and invalid kek ids"}},
	}
}

func kbBehaviourMutations() map[string]kbMut {
	return map[string]kbMut{
		"key repeats": {func() *mutKB {
			var p0, w0 []byte
			return &mutKB{gen: func(n kbx, c context.Context, k string, a []byte) ([]byte, []byte, error) {
				if p0 == nil {
					p0, w0, _ = n.GenerateDEK(c, k, a)
				}
				return append([]byte(nil), p0...), append([]byte(nil), w0...), nil
			}}
		}(), []string{"keys are fresh and results are copies"}},
		"nil aad differs from empty": {&mutKB{unw: func(n kbx, c context.Context, k string, w, a []byte) ([]byte, error) {
			if a == nil {
				a = []byte("nil")
			}
			return n.Unwrap(c, k, w, a)
		}}, []string{"nil aad equals empty aad"}},
		"context ignored": {&mutKB{unw: func(n kbx, _ context.Context, k string, w, a []byte) ([]byte, error) {
			return n.Unwrap(context.Background(), k, w, a)
		}}, []string{"cancelled context"}},
		"probe fails": {&mutKB{probe: func() error { return errors.New("down") }}, []string{"provider caps and probe"}},
	}
}

func TestMutationKeybox(t *testing.T) {
	cases := kbWrapMutations()
	for k, v := range kbBehaviourMutations() {
		cases[k] = v
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rr := newRecRunner(t)
			execute[KeyboxSubject](rr, func(t T) KeyboxSubject {
				f, _ := keybox.NewFake("kek-a", "kek-b")
				m := *tc.m
				m.kbx = f
				return KeyboxSubject{Box: &m, KEKA: "kek-a", KEKB: "kek-b"}
			}, func(s KeyboxSubject) ports.Caps { return s.Box.Caps() }, keyboxCases())
			rr.mustFail(tc.want...)
		})
	}
}
