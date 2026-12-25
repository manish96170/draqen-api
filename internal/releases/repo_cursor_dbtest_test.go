//go:build dbtest

package releases_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/releases"
)

func forge(tok string) string {
	return forgeCursor(tok, []byte(`{"k":"0","i":"`+uuid.New().String()+`"}`))
}

func TestVersionCursorTamperAndForeignRejected(t *testing.T) {
	r := newRig(t, "q")
	for i := 0; i < 4; i++ {
		r.add(t, fmt.Sprint("v", i), releases.ScopeTeam, &r.t1, nil)
	}
	r.tx(t, func(ctx context.Context, q db.Tx) error {
		pg, err := r.store.List(ctx, q, r.ws, releases.ListQuery{TeamID: &r.t1, First: 2})
		if err != nil || !pg.HasNext {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(pg.EndCursor)
		mod := append([]byte(nil), raw...)
		mod[20] ^= 1
		cases := map[string]releases.ListQuery{
			"modified":     {TeamID: &r.t1, After: base64.RawURLEncoding.EncodeToString(mod)},
			"re-encoded":   {TeamID: &r.t1, After: forge(pg.EndCursor)},
			"truncated":    {TeamID: &r.t1, After: pg.EndCursor[:len(pg.EndCursor)-3]},
			"other team":   {TeamID: &r.t2, After: pg.EndCursor},
			"no filter":    {After: pg.EndCursor},
			"other filter": {TeamID: &r.t1, After: pg.EndCursor, States: []releases.State{releases.StatePlanned}},
			"other viewer": {TeamID: &r.t1, After: pg.EndCursor, Viewer: &r.member},
		}
		for n, in := range cases {
			if _, err := r.store.List(ctx, q, r.ws, in); !errors.Is(err, releases.ErrBadCursor) {
				t.Errorf("%s: %v", n, err)
			}
		}
		if _, err := r.store.List(ctx, q, id("otherws"), releases.ListQuery{TeamID: &r.t1, After: pg.EndCursor}); !errors.Is(err, releases.ErrBadCursor) {
			t.Errorf("other workspace: %v", err)
		}
		rotated := releases.PgStore{Ring: ringOf(t, keyB, keyA)}
		if _, err := rotated.List(ctx, q, r.ws, releases.ListQuery{TeamID: &r.t1, After: pg.EndCursor}); err != nil {
			t.Errorf("after rotation (old key kept): %v", err)
		}
		if _, err := (releases.PgStore{Ring: ringOf(t, keyB)}).List(ctx, q, r.ws, releases.ListQuery{TeamID: &r.t1, After: pg.EndCursor}); !errors.Is(err, releases.ErrBadCursor) {
			t.Errorf("old key removed: %v", err)
		}
		if _, err := r.store.ListIssues(ctx, q, allVisible{r.ws}, reqctx.Actor{WorkspaceID: r.ws}, releases.IssuesQuery{VersionID: uuid.New(), Kind: releases.KindFix, After: pg.EndCursor}); !errors.Is(err, releases.ErrBadCursor) {
			t.Errorf("versions cursor on the issues list: %v", err)
		}
		if _, err := (releases.PgStore{}).List(ctx, q, r.ws, releases.ListQuery{}); !errors.Is(err, releases.ErrNoCursorKey) {
			t.Errorf("no key: %v", err)
		}
		return nil
	})
}

func TestIssueCursorTamperAndForeignRejected(t *testing.T) {
	r := newRig(t, "s")
	v, v2 := r.add(t, "v1", releases.ScopeTeam, &r.t1, nil), r.add(t, "v2", releases.ScopeTeam, &r.t1, nil)
	for i := 0; i < 4; i++ {
		r.link(t, r.issue(t, fmt.Sprint("c", i), r.t1, nil, "started", fmt.Sprintf("k%d", i)), v.ID, "fix")
	}
	actor := reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal"}
	r.tx(t, func(ctx context.Context, q db.Tx) error {
		in := releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, First: 2}
		pg, err := r.store.ListIssues(ctx, q, allVisible{r.ws}, actor, in)
		if err != nil || !pg.HasNext {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(pg.EndCursor)
		mod := append([]byte(nil), raw...)
		mod[20] ^= 1
		open := true
		cases := map[string]releases.IssuesQuery{
			"modified":      {VersionID: v.ID, Kind: releases.KindFix, After: base64.RawURLEncoding.EncodeToString(mod)},
			"re-encoded":    {VersionID: v.ID, Kind: releases.KindFix, After: forge(pg.EndCursor)},
			"truncated":     {VersionID: v.ID, Kind: releases.KindFix, After: pg.EndCursor[:len(pg.EndCursor)-3]},
			"other version": {VersionID: v2.ID, Kind: releases.KindFix, After: pg.EndCursor},
			"other kind":    {VersionID: v.ID, Kind: releases.KindAffects, After: pg.EndCursor},
			"other filter":  {VersionID: v.ID, Kind: releases.KindFix, Unresolved: &open, After: pg.EndCursor},
		}
		for n, c := range cases {
			if _, err := r.store.ListIssues(ctx, q, allVisible{r.ws}, actor, c); !errors.Is(err, releases.ErrBadCursor) {
				t.Errorf("%s: %v", n, err)
			}
		}
		in.After = pg.EndCursor
		if _, err := r.store.ListIssues(ctx, q, allVisible{r.ws}, reqctx.Actor{WorkspaceID: id("otherws")}, in); !errors.Is(err, releases.ErrBadCursor) {
			t.Errorf("other workspace: %v", err)
		}
		if _, err := (releases.PgStore{}).ListIssues(ctx, q, allVisible{r.ws}, actor, in); !errors.Is(err, releases.ErrNoCursorKey) {
			t.Errorf("no key: %v", err)
		}
		return nil
	})
}
