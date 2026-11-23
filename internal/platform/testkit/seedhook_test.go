package testkit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func trace(out *[]string) func(string) SeedHook {
	return func(name string) SeedHook {
		return SeedHook{Name: name, Run: func(_ context.Context, _ db.Querier, e SeedEnv) error {
			*out = append(*out, name+":"+e.NewID().String()+":"+string(rune('a'+e.Rand.IntN(26))))
			return nil
		}}
	}
}

func TestSeedHooksDeterministicAndIndependentOfOthers(t *testing.T) {
	run := func(names ...string) []string {
		var out []string
		r, mk := NewSeedRegistry(), trace(&out)
		for _, n := range names {
			r.Register(mk(n))
		}
		if err := r.Run(context.Background(), nil, "tiny", 7); err != nil {
			t.Fatal(err)
		}
		return out
	}
	a, b := run("issues", "comments", "teams"), run("teams", "issues", "comments")
	if strings.Join(a, ",") != strings.Join(b, ",") || !strings.HasPrefix(a[0], "comments:") {
		t.Fatalf("order or output depends on registration order: %v %v", a, b)
	}
	only := run("issues")
	if only[0] != a[1] {
		t.Fatalf("a hook's output changed when another hook was added: %v vs %v", only, a)
	}
	var seeds [2]uuid.UUID
	for i, s := range []int64{7, 8} {
		r := NewSeedRegistry()
		r.Register(SeedHook{Name: "x", Run: func(_ context.Context, _ db.Querier, e SeedEnv) error { seeds[i] = e.NewID(); return nil }})
		_ = r.Run(context.Background(), nil, "tiny", s)
	}
	if seeds[0] == seeds[1] {
		t.Fatal("different seeds must give different ids")
	}
}

func TestSeedRegistryRefusals(t *testing.T) {
	r := NewSeedRegistry()
	for name, f := range map[string]func(){
		"empty name": func() { r.Register(SeedHook{Run: func(context.Context, db.Querier, SeedEnv) error { return nil }}) },
		"nil run":    func() { r.Register(SeedHook{Name: "x"}) },
		"duplicate": func() {
			h := SeedHook{Name: "d", Run: func(context.Context, db.Querier, SeedEnv) error { return nil }}
			r.Register(h)
			r.Register(h)
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s must panic", name)
				}
			}()
			f()
		}()
	}
	if err := r.Run(context.Background(), nil, "huge", 1); err == nil {
		t.Fatal("unknown profile must be refused")
	}
	r2 := NewSeedRegistry()
	boom := errors.New("boom")
	r2.Register(SeedHook{Name: "bad", Run: func(context.Context, db.Querier, SeedEnv) error { return boom }})
	if err := r2.Run(context.Background(), nil, "tiny", 1); !errors.Is(err, boom) || !strings.Contains(err.Error(), `"bad"`) {
		t.Fatalf("%v", err)
	}
}

func TestSeedHooksOnRealDBAreByteIdentical(t *testing.T) {
	dump := func() string {
		d := NewDBWith(t, Options{OwnerSQL: `CREATE TABLE public.seeded (id uuid PRIMARY KEY, n int)`})
		r := NewSeedRegistry()
		r.Register(SeedHook{Name: "seeded", Run: func(ctx context.Context, q db.Querier, e SeedEnv) error {
			for range 5 {
				if _, err := q.Exec(ctx, `INSERT INTO public.seeded VALUES ($1, $2)`, e.NewID(), e.Rand.IntN(1000)); err != nil {
					return err
				}
			}
			return nil
		}})
		if err := r.Run(context.Background(), d.Pool(), "tiny", 42); err != nil {
			t.Fatal(err)
		}
		var s string
		if err := d.Pool().QueryRow(context.Background(), `SELECT md5(string_agg(id::text || n::text, ',' ORDER BY id)) FROM public.seeded`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if a, b := dump(), dump(); a != b {
		t.Fatalf("same seed, different dump: %s %s", a, b)
	}
}
