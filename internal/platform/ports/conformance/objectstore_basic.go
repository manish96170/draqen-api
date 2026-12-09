package conformance

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func basicOSCases() []Case[ObjectStoreSubject] {
	return []Case[ObjectStoreSubject]{
		{Name: "provider caps and probe", Run: func(t T, s ObjectStoreSubject) {
			probeAndCaps(t, s.Store, objectstore.KnownCaps(), nil)
		}},
		osCase("round trip, overwrite and info", func(x osx) {
			k := x.at("a/b c+ü")
			in := x.write(k, "hello", objectstore.PutOpts{ContentType: "text/plain"})
			if in.Size != 5 || in.Key != k || in.Bucket != x.b {
				x.t.Fatalf("put info %+v", in)
			}
			x.write(k, "bye", objectstore.PutOpts{})
			h, err := x.s.Head(bg(), x.b, k)
			if err != nil || h.Size != 3 || h.Key != k || x.body(k) != "bye" {
				x.t.Fatalf("head %+v %v", h, err)
			}
			rc, gi, err := x.s.Get(bg(), x.b, k, objectstore.GetOpts{})
			noErr(x.t, err, "get")
			_ = rc.Close()
			if gi.Size != 3 {
				x.t.Errorf("get info %+v", gi)
			}
		}),
		osCase("binary and empty bodies", func(x osx) {
			x.write(x.at("e"), "", objectstore.PutOpts{})
			if x.body(x.at("e")) != "" {
				x.t.Errorf("empty object is not empty")
			}
			bin := make([]byte, 300<<10)
			for i := range bin {
				bin[i] = byte(i * 7)
			}
			_, err := x.s.Put(bg(), x.b, x.at("bin"), bytes.NewReader(bin), objectstore.PutOpts{})
			noErr(x.t, err, "put binary")
			if got := x.body(x.at("bin")); got != string(bin) {
				x.t.Errorf("binary body differs (%d bytes)", len(got))
			}
		}),
		osCase("a key and its children are different objects", func(x osx) {
			x.write(x.at("a"), "1", objectstore.PutOpts{})
			x.write(x.at("a/b"), "2", objectstore.PutOpts{})
			x.write(x.at("a//b/"), "3", objectstore.PutOpts{})
			if x.body(x.at("a")) != "1" || x.body(x.at("a/b")) != "2" || x.body(x.at("a//b/")) != "3" {
				x.t.Errorf("keys collided")
			}
		}),
	}
}

func moreBasicOSCases() []Case[ObjectStoreSubject] {
	return []Case[ObjectStoreSubject]{
		osCase("missing and delete", func(x osx) {
			_, _, err := x.s.Get(bg(), x.b, x.at("nope"), objectstore.GetOpts{})
			kindIs(x.t, err, ports.KindNotFound)
			_, err = x.s.Head(bg(), x.b, x.at("nope"))
			kindIs(x.t, err, ports.KindNotFound)
			noErr(x.t, x.s.Delete(bg(), x.b, x.at("nope")), "delete of an absent key")
			x.write(x.at("d"), "x", objectstore.PutOpts{})
			noErr(x.t, x.s.Delete(bg(), x.b, x.at("d")), "delete")
			_, err = x.s.Head(bg(), x.b, x.at("d"))
			kindIs(x.t, err, ports.KindNotFound)
		}),
		osCase("cancelled context stores nothing", func(x osx) {
			ctx, cancel := context.WithCancel(bg())
			cancel()
			_, err := x.s.Put(ctx, x.b, x.at("c"), strings.NewReader("x"), objectstore.PutOpts{})
			kindIs(x.t, err, ports.KindTimeout)
			_, err = x.s.Head(bg(), x.b, x.at("c"))
			kindIs(x.t, err, ports.KindNotFound)
		}),
		osCase("conditional put has one winner", func(x osx) {
			var wins, conflicts atomic.Int32
			var wg sync.WaitGroup
			for i := 0; i < 6; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, err := x.s.Put(bg(), x.b, x.at("race"), strings.NewReader("x"), objectstore.PutOpts{IfNoneMatch: true})
					switch ports.KindOf(err) {
					case "":
						wins.Add(1)
					case ports.KindConflict:
						conflicts.Add(1)
					default:
						x.t.Errorf("unexpected %v", err)
					}
				}()
			}
			wg.Wait()
			if wins.Load() != 1 || conflicts.Load() != 5 {
				x.t.Errorf("wins %d conflicts %d", wins.Load(), conflicts.Load())
			}
		}, objectstore.CapConditionalPut),
		osCase("conditional put keeps the first object", func(x osx) {
			x.write(x.at("c"), "1", objectstore.PutOpts{IfNoneMatch: true})
			_, err := x.s.Put(bg(), x.b, x.at("c"), strings.NewReader("2"), objectstore.PutOpts{IfNoneMatch: true})
			kindIs(x.t, err, ports.KindConflict)
			if x.body(x.at("c")) != "1" {
				x.t.Errorf("a conditional put replaced the object")
			}
		}, objectstore.CapConditionalPut),
	}
}
