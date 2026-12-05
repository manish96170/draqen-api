package devtool

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// SeedProfiles is the closed list of testing-strategy section 4 (testkit.SeedProfiles holds the same list).
func SeedProfiles() []string { return []string{"tiny", "small", "large", "xl"} }

// SeedRequest is one `dq seed` call.
type SeedRequest struct {
	Profile   string
	Seed      int64
	Workspace string
}

// SeedFunc applies the deterministic seed for the request to the dev database.
type SeedFunc func(ctx context.Context, r SeedRequest) error

// seed validates the flags and calls the injected seeder. The generators that fill the database belong to F00-U27/U28, so without one the
// command is an open item (exit 3) and `dq dev` skips it with a notice.
func (e Env) seed(ctx context.Context, args []string) error {
	fs := e.flags("seed")
	profile := fs.String("profile", "tiny", "tiny|small|large|xl")
	n := fs.Int64("seed", 1, "random seed; the same profile and seed give the same data")
	ws := fs.String("workspace", "", "workspace slug")
	if err := e.parse(fs, args); err != nil {
		return err
	}
	if !slices.Contains(SeedProfiles(), *profile) {
		return fmt.Errorf("%w: profile %q, want one of %s", ErrUsage, *profile, strings.Join(SeedProfiles(), ", "))
	}
	if err := e.guardStage("seed"); err != nil {
		return err
	}
	if e.Seed == nil {
		return fmt.Errorf("%w: no seed generators are registered yet (F00-U27/U28)", ErrOpen)
	}
	return e.Seed(ctx, SeedRequest{Profile: *profile, Seed: *n, Workspace: *ws})
}
