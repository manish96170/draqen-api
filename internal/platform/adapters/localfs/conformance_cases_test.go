package localfs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type tcase = func(*testing.T, objectstore.Store, *clock.FakeClock)

func cases() map[string]tcase {
	m := edgeCases()
	for k, v := range basicCases() {
		m[k] = v
	}
	return m
}

func basicCases() map[string]tcase {
	return map[string]tcase{
		"round trip and overwrite": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			in := putS(t, s, "a/b c+ü", "hello", objectstore.PutOpts{ContentType: "text/plain"})
			if in.Size != 5 || in.Key != "a/b c+ü" || in.Bucket != objectstore.Files {
				t.Fatalf("%+v", in)
			}
			putS(t, s, "a/b c+ü", "bye", objectstore.PutOpts{})
			h, err := s.Head(bg, objectstore.Files, "a/b c+ü")
			if err != nil || h.Size != 3 || getS(t, s, "a/b c+ü") != "bye" {
				t.Fatalf("%+v %v", h, err)
			}
		},
		"prefix key and its child coexist": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			putS(t, s, "a", "1", objectstore.PutOpts{})
			putS(t, s, "a/b", "2", objectstore.PutOpts{})
			putS(t, s, "a//b/", "3", objectstore.PutOpts{})
			if getS(t, s, "a") != "1" || getS(t, s, "a/b") != "2" || getS(t, s, "a//b/") != "3" {
				t.Fatal("keys collided")
			}
		},
		"empty object": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			putS(t, s, "e", "", objectstore.PutOpts{})
			if getS(t, s, "e") != "" {
				t.Fatal("not empty")
			}
		},
		"missing": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			_, _, err := s.Get(bg, objectstore.Files, "nope", objectstore.GetOpts{})
			kind(t, err, ports.KindNotFound)
			_, err = s.Head(bg, objectstore.Files, "nope")
			kind(t, err, ports.KindNotFound)
			if err := s.Delete(bg, objectstore.Files, "nope"); err != nil {
				t.Fatal(err)
			}
		},
		"conditional put": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			putS(t, s, "c", "1", objectstore.PutOpts{IfNoneMatch: true})
			_, err := s.Put(bg, objectstore.Files, "c", strings.NewReader("2"), objectstore.PutOpts{IfNoneMatch: true})
			kind(t, err, ports.KindConflict)
			if getS(t, s, "c") != "1" {
				t.Fatal("conditional put replaced")
			}
		},
		"retention": retention,
		"range":     ranges,
		"list":      list,
	}
}

func edgeCases() map[string]tcase {
	return map[string]tcase{
		"invalid arguments": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			for _, k := range []string{"", "/a", "a/../b", "./a", "a\x00b", strings.Repeat("x", 1025), "\xff"} {
				_, err := s.Put(bg, objectstore.Files, k, strings.NewReader("x"), objectstore.PutOpts{})
				kind(t, err, ports.KindInvalid)
				_, err = s.Head(bg, objectstore.Files, k)
				kind(t, err, ports.KindInvalid)
			}
			_, err := s.Head(bg, "nobucket", "k")
			kind(t, err, ports.KindInvalid)
			_, err = s.Put(bg, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{SSE: "x"})
			kind(t, err, ports.KindUnsupported)
			_, _, err = s.Get(bg, objectstore.Files, "k", objectstore.GetOpts{VersionID: "v"})
			kind(t, err, ports.KindUnsupported)
		},
		"cancelled context": func(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
			ctx, cancel := context.WithCancel(bg)
			cancel()
			_, err := s.Put(ctx, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{})
			kind(t, err, ports.KindTimeout)
			if !errors.Is(err, ports.ErrTimeout) {
				t.Fatal("not a timeout")
			}
			if _, err := s.Head(bg, objectstore.Files, "k"); ports.KindOf(err) != ports.KindNotFound {
				t.Fatalf("cancelled put stored data: %v", err)
			}
		},
	}
}
