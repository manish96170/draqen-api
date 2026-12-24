package router_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type mux struct{ h http.Handler }

func (m *mux) Handle(_ string, h http.Handler) { m.h = h }

func TestBootAgainstGeneratedRoutes(t *testing.T) {
	if len(gen.Routes) == 0 || len(gen.Routes) != len(gen.Meta) {
		t.Fatalf("generated table: %d routes, %d meta", len(gen.Routes), len(gen.Meta))
	}
	meta, err := router.MetaIndex(gen.Routes, gen.Meta, func(m gen.RouteMeta) string { return m.OperationID })
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range gen.Routes {
		if m, ok := meta(rt.OperationID); !ok || m.Pattern != rt.Pattern || m.Method != rt.Method {
			t.Fatalf("meta for %s: %+v", rt.OperationID, m)
		}
		if _, err := router.ParseResponseSchemas(rt.ResponseSchemas); err != nil {
			t.Fatalf("%s: %v", rt.OperationID, err)
		}
	}
	claim, reveal := map[string]bool{}, map[string]bool{}
	for _, m := range gen.Meta {
		claim[m.OperationID], reveal[m.OperationID] = m.IdempotentClaimOnly, m.RevealOnce
	}
	// Every idempotent route that is neither claim-only nor reveal-once is a stored-body route of some module (fields writes): the boot check
	// needs its mode, so the test declares the mode the module would declare.
	stored := map[string]router.IdemRoute{}
	for _, rt := range gen.Routes {
		if rt.Idempotent && !claim[rt.OperationID] && !reveal[rt.OperationID] {
			stored[rt.OperationID] = router.IdemRoute{Mode: router.IdemStoreBody, Authorize: func(context.Context, *router.Request) error { return nil }}
		}
	}
	idem := &router.IdempotencyConfig{Store: &testkit.Idempotency{}, Options: router.IdempotencyOptions{Routes: stored,
		RevealOnce: func(op string) bool { return reveal[op] }, ClaimOnly: func(op string) bool { return claim[op] }}}
	reg, err := router.NewRegistry(gen.Routes, router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Idempotency: idem})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			p, _ := recover().(string)
			if !strings.Contains(p, "routes without a handler") || !strings.Contains(p, "getHealth") || !strings.Contains(p, "getVersion") {
				t.Fatalf("boot did not fail listing the routes: %q", p)
			}
		}()
		reg.Mount(&mux{})
	}()
	for _, rt := range gen.Routes {
		reg.Handle(rt.OperationID, func(context.Context, *router.Request) (*router.Response, error) {
			return router.JSON(200, map[string]string{"ok": "1"}), nil
		})
	}
	m := &mux{}
	reg.Mount(m)
	w := httptest.NewRecorder()
	m.h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/health", nil))
	if w.Code != 200 || w.Header().Get("X-Request-Id") == "" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}
