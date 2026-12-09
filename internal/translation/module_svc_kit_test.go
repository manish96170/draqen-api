package translation_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

// rig is a service with in-memory collaborators.
type rig struct {
	svc    *translation.Service
	deps   translation.Deps
	acc    *skAccess
	ws     *skWS
	ev     *skEvents
	prov   *skProviders
	cache  *translation.Cache
	mem    *store.MemCache
	led    *store.MemLedger
	meter  *meter
	loader *skLoader
	clk    *clock.FakeClock
}

func newRig(t *testing.T, plan *int64, refs ...translation.ProviderRef) *rig {
	t.Helper()
	b, led, m, clk := newBudget(t, plan)
	return newRigB(t, b, led, m, clk, nil, refs...)
}

func newRigB(t *testing.T, b *translation.Budget, led *store.MemLedger, m *meter, clk *clock.FakeClock, cs translation.CacheStore, refs ...translation.ProviderRef) *rig {
	t.Helper()
	mem := store.NewMemCache(clk)
	if cs == nil {
		cs = mem
	}
	c, err := translation.NewCache(cs, translation.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{acc: &skAccess{deny: map[string]error{}}, ev: &skEvents{}, prov: &skProviders{refs: refs}, cache: c, mem: mem, led: led,
		meter: m, loader: &skLoader{kind: "comment"}, clk: clk,
		ws: &skWS{set: translation.Settings{Enabled: true, ExternalAllowed: true, CacheIdleDays: 30}, langs: map[string]bool{"es": true, "fr": true, "en": true}}}
	ld := translation.NewLoaders()
	if err := ld.Register(r.loader); err != nil {
		t.Fatal(err)
	}
	r.deps = translation.Deps{Access: r.acc, Workspace: r.ws, Providers: r.prov, Loaders: ld, Cache: c, Budget: b, Events: r.ev}
	r.rebuild(t)
	return r
}

var skActor = reqctx.Actor{WorkspaceID: wsA, UserID: uuid.MustParse("0000000c-0000-4000-8000-000000000003")}

// docOf builds a doc node with one paragraph per text.
func docOf(texts ...string) []byte {
	var kids []any
	for _, s := range texts {
		kids = append(kids, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": s}}})
	}
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": kids})
	return b
}

// textsOf lists the paragraph texts of a doc.
func textsOf(t *testing.T, doc []byte) []string {
	t.Helper()
	var d struct {
		Content []struct{ Content []struct{ Text string } }
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range d.Content {
		var sb strings.Builder
		for _, n := range p.Content {
			sb.WriteString(n.Text)
		}
		out = append(out, sb.String())
	}
	return out
}

func refOf(t *testing.T, name string, tr providers.Translator) translation.ProviderRef {
	t.Helper()
	reg := providers.NewRegistry(clock.Fake(t0), providers.BreakerConfig{})
	if err := reg.Register(name, 0, tr); err != nil {
		t.Fatal(err)
	}
	return translation.ProviderRef{Name: name, Kind: tr.Kind(), Caps: tr.Caps(), Budget: translation.Provider{ID: name},
		Chain: providers.NewChain(reg, providers.ChainConfig{}), Detect: tr.Detect}
}

// withBudget sets the budget view (caps, own endpoint) of a provider.
func withBudget(r translation.ProviderRef, p translation.Provider) translation.ProviderRef {
	p.ID = r.Budget.ID
	r.Budget = p
	return r
}

func i64p(n int64) *int64 { return &n }

func r0() *clock.FakeClock { return clock.Fake(t0) }

func (r *rig) rebuild(t *testing.T) {
	t.Helper()
	svc, err := translation.NewService(r.deps)
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
}

func (r *rig) setGlossaries(t *testing.T, g translation.Glossaries) {
	t.Helper()
	r.deps.Glossaries = g
	r.rebuild(t)
}

// firstNonNil mirrors a real outbox write, which fails on a context that is done.
func firstNonNil(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
