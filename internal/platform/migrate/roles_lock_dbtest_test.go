//go:build dbtest

package migrate

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// release frees the advisory lock explicitly: a second session takes it while the first connection is still open.
func TestRolesLockIsReleasedExplicitlyWhileTheConnectionStaysOpen(t *testing.T) {
	ctx := context.Background()
	dsn := startPG(t)
	a, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(ctx) }()
	b, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close(ctx) }()
	release, err := lockRoles(ctx, a, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var got bool
	if err := b.QueryRow(ctx, rolesLockSQL).Scan(&got); err != nil || got {
		t.Fatalf("the lock was not held: %v %v", got, err)
	}
	release()
	if err := b.QueryRow(ctx, rolesLockSQL).Scan(&got); err != nil || !got {
		t.Fatalf("the lock was not released (session still open): %v %v", got, err)
	}
}
