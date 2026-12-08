package segment

import (
	"reflect"
	"strings"
	"testing"
)

const propCases = 400

func TestPropertyIdentityRoundTrip(t *testing.T) {
	for seed := int64(0); seed < propCases; seed++ {
		g := newGen(seed)
		doc := string(g.doc())
		for _, m := range bothModes {
			g.opt.Mode = m
			ex, err := Extract([]byte(doc), g.opt)
			if err != nil {
				t.Fatalf("seed %d mode %d: %v", seed, m, err)
			}
			if got := mustRebuild(t, ex, sources(ex)); got != doc {
				t.Fatalf("seed %d mode %d: identity broke\nwant %s\ngot  %s", seed, m, doc, got)
			}
		}
	}
}

func TestPropertyNothingProtectedReachesProvider(t *testing.T) {
	for seed := int64(0); seed < propCases; seed++ {
		g := newGen(seed)
		doc := g.doc()
		for _, m := range bothModes {
			g.opt.Mode = m
			all := strings.Join(sources(mustExtract(t, string(doc), g.opt)), "\n")
			for _, c := range g.canary {
				if strings.Contains(all, c) {
					t.Fatalf("seed %d: %q reached the payload:\n%s", seed, c, all)
				}
			}
			for _, u := range g.unknown {
				if !strings.Contains(all, u) {
					t.Fatalf("seed %d: unknown key %q was protected", seed, u)
				}
			}
		}
	}
}

// A translator that changes every piece of text, keeps the tokens in place: the shape of the document must not change.
func TestPropertyStructurePreserved(t *testing.T) {
	for seed := int64(0); seed < propCases; seed++ {
		g := newGen(seed)
		doc := string(g.doc())
		for _, m := range bothModes {
			g.opt.Mode = m
			ex := mustExtract(t, doc, g.opt)
			tr := make([]string, len(ex.Blocks))
			for i, b := range ex.Blocks {
				tr[i] = mapText(b.Source, func(s string) string {
					if s == "" {
						return s
					}
					return "שלום " + strings.ToUpper(s) + " 日本"
				})
			}
			out := mustRebuild(t, ex, tr)
			if !reflect.DeepEqual(skeleton(decode(t, doc)), skeleton(decode(t, out))) {
				t.Fatalf("seed %d: shape changed\nwant %s\ngot  %s", seed, doc, out)
			}
		}
	}
}
