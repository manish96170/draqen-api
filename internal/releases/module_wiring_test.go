package releases_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/releases"
)

// Boot wiring: the key of the module is the one derived from the server key of the deployment for purpose "releases", an explicit key wins.
func TestRegisterFeedsTheDerivedCursorKey(t *testing.T) {
	ring := testRing(t)
	want, err := ring.DeriveKey("releases")
	if err != nil {
		t.Fatal(err)
	}
	w := wire(t, releases.Module{}, ring)
	w.seed(t, "v1")
	if r := w.Do(t, w.me, "GET", "/v1/versions", nil); r.Status != http.StatusOK || !bytes.Equal(*w.seen, want) || len(want) < releases.MinCursorKey {
		t.Fatalf("derived key: status %d, key matches %v", r.Status, bytes.Equal(*w.seen, want))
	}
	explicit := bytes.Repeat([]byte{9}, 32)
	w = wire(t, releases.Module{CursorKey: explicit}, ring)
	w.seed(t, "v1")
	if r := w.Do(t, w.me, "GET", "/v1/versions", nil); r.Status != http.StatusOK || !bytes.Equal(*w.seen, explicit) {
		t.Fatalf("explicit key: %d", r.Status)
	}
}

// Without the server key (no CURSOR_KEY_REF) boot still succeeds and both list routes answer 503, not a 5xx without a problem and not a panic.
func TestRegisterWithoutServerKeyAnswers503(t *testing.T) {
	w := wire(t, releases.Module{}, nil)
	w.seed(t, "v1")
	if len(*w.seen) != 0 {
		t.Fatal("key set without a server key")
	}
	r := w.Do(t, w.me, "GET", "/v1/versions", nil)
	if r.Status != http.StatusServiceUnavailable || problemCode(t, r) != "service_unavailable" {
		t.Fatalf("listVersions without key: %d %s", r.Status, r.Body)
	}
	for id := range w.mem.rows {
		if r := w.Do(t, w.me, "GET", "/v1/versions/"+id.String()+"/issues", nil); r.Status != http.StatusServiceUnavailable {
			t.Fatalf("listVersionIssues without key: %d %s", r.Status, r.Body)
		}
	}
	// the operations that need no cursor keep working
	for id := range w.mem.rows {
		if r := w.Do(t, w.me, "GET", "/v1/versions/"+id.String(), nil); r.Status != http.StatusOK {
			t.Fatalf("get without key: %d %s", r.Status, r.Body)
		}
	}
}

// End to end through the router: a valid page, a valid second page from its cursor, and a tampered cursor answers 400.
func TestListRouteEndToEndWithSealedCursor(t *testing.T) {
	w := wire(t, releases.Module{}, testRing(t))
	w.seed(t, "a", "b", "c")
	var pg struct {
		Nodes    []map[string]any
		PageInfo struct {
			HasNextPage bool   `json:"has_next_page"`
			EndCursor   string `json:"end_cursor"`
		} `json:"page_info"`
	}
	r := w.Do(t, w.me, "GET", "/v1/versions?first=1", nil)
	if r.Status != http.StatusOK {
		t.Fatalf("page 1: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &pg)
	if len(pg.Nodes) != 1 || !pg.PageInfo.HasNextPage || pg.PageInfo.EndCursor == "" {
		t.Fatalf("page 1: %+v", pg)
	}
	cur := pg.PageInfo.EndCursor
	if r := w.Do(t, w.me, "GET", "/v1/versions?first=1&after="+cur, nil); r.Status != http.StatusOK {
		t.Fatalf("page 2: %d %s", r.Status, r.Body)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(cur)
	raw[2] ^= 1
	forged := base64.RawURLEncoding.EncodeToString(raw)
	for name, c := range map[string]string{"altered": forged, "truncated": cur[:len(cur)-4], "garbage": "abc"} {
		if r := w.Do(t, w.me, "GET", "/v1/versions?first=1&after="+c, nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s cursor: %d %s", name, r.Status, r.Body)
		}
	}
}

// The real store fails closed on its own: no key, a short key, either list.
func TestPgStoreListsNeedAKey(t *testing.T) {
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: uuid.New()})
	for _, st := range []releases.PgStore{{}, {CursorKey: []byte("short")}} {
		if _, err := st.List(ctx, nil, uuid.New(), releases.ListQuery{}); !errors.Is(err, releases.ErrNoCursorKey) {
			t.Errorf("List: %v", err)
		}
		if _, err := st.ListIssues(ctx, nil, &testkit.Composer{}, reqctx.Actor{}, releases.IssuesQuery{VersionID: uuid.New(), Kind: releases.KindFix}); !errors.Is(err, releases.ErrNoCursorKey) {
			t.Errorf("ListIssues: %v", err)
		}
	}
}
