package testkit

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// SeedProfiles is the closed profile list of testing-strategy section 4.
var SeedProfiles = []string{"tiny", "small", "large", "xl"}

// SeedEnv is everything a hook may use to stay deterministic: its own PCG stream, its own id generator over its own clock frozen at Epoch.
// A hook must not read the wall clock or global randomness (clocklint), so the same (profile, seed) gives byte-identical data whichever
// other hooks are registered. Unapproved export (the spec names seed hooks but no Go shape; U28 owns the default generators).
type SeedEnv struct {
	Profile string
	Seed    int64
	Clock   *Clock
	NewID   func() uuid.UUID
	Rand    *SeedRand
}

// SeedHook is one module generator. Name is unique and orders the run (ascending).
type SeedHook struct {
	Name string
	Run  func(ctx context.Context, q db.Querier, env SeedEnv) error
}

// SeedRegistry holds hooks; safe for concurrent Register and Run.
type SeedRegistry struct {
	mu    sync.Mutex
	hooks map[string]SeedHook
}

func NewSeedRegistry() *SeedRegistry { return &SeedRegistry{hooks: map[string]SeedHook{}} }

// Register panics (at boot of a test) on an empty name, a nil Run or a duplicate name.
func (r *SeedRegistry) Register(h SeedHook) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if h.Name == "" || h.Run == nil {
		panic("testkit: seed hook needs a name and a Run func")
	}
	if _, dup := r.hooks[h.Name]; dup {
		panic(fmt.Sprintf("testkit: seed hook %q registered twice", h.Name))
	}
	r.hooks[h.Name] = h
}

// Run executes every hook in name order. An unknown profile is an error before any hook runs; the first hook error stops the run and
// names the hook. The caller owns the transaction.
func (r *SeedRegistry) Run(ctx context.Context, q db.Querier, profile string, seed int64) error {
	if !slices.Contains(SeedProfiles, profile) {
		return fmt.Errorf("testkit: unknown seed profile %q (want tiny, small, large or xl)", profile)
	}
	r.mu.Lock()
	names := make([]string, 0, len(r.hooks))
	for n := range r.hooks {
		names = append(names, n)
	}
	slices.Sort(names)
	hooks := make([]SeedHook, len(names))
	for i, n := range names {
		hooks[i] = r.hooks[n]
	}
	r.mu.Unlock()
	for _, h := range hooks {
		if err := h.Run(ctx, q, envFor(h.Name, profile, seed)); err != nil {
			return fmt.Errorf("testkit: seed hook %q: %w", h.Name, err)
		}
	}
	return nil
}

func envFor(name, profile string, seed int64) SeedEnv {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	sub := int64(h.Sum64()) ^ seed //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
	clk := NewEpochClock()
	return SeedEnv{Profile: profile, Seed: seed, Clock: clk, NewID: NewIDs(sub, clk), Rand: &SeedRand{s: uint64(seed) ^ h.Sum64()}} //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
}

// SeedRand is a small splitmix64 stream (math/rand is barred outside clock and ids by clocklint, F00 RULE-25). IntN has a modulo bias far
// below test relevance. Not safe for concurrent use; every hook gets its own.
type SeedRand struct{ s uint64 }

func (r *SeedRand) Uint64() uint64 {
	r.s += 0x9e3779b97f4a7c15
	z := r.s
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

// IntN returns a value in [0, n); it panics when n <= 0.
func (r *SeedRand) IntN(n int) int {
	if n <= 0 {
		panic("testkit: SeedRand.IntN needs n > 0")
	}
	return int(r.Uint64() % uint64(n)) //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
}
