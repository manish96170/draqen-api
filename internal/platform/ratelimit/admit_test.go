package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func code(err error) apperr.Code {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func TestAdmitNumbersAndHeaders(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), nil)
	res, err := e.Admit(context.Background(), sub(wsA), getRoute, 150)
	if err != nil {
		t.Fatal(err)
	}
	if res.RequestsLimit != 2500 || res.RequestsRemaining != 2499 || res.ComplexityLimit != 3_000_000 || res.ComplexityRemaining != 3_000_000-150 {
		t.Fatalf("%+v", res)
	}
	if res.RequestsResetMS != t0.UnixMilli()+int64(1/(2500.0/3600)*1000+1) && res.RequestsResetMS <= t0.UnixMilli() {
		t.Fatalf("reset %d", res.RequestsResetMS)
	}
	h := Headers(res)
	if h.Get("X-RateLimit-Requests-Limit") != "2500" || h.Get("X-Complexity") != "150" || h.Get("X-RateLimit-Endpoint-Requests-Limit") != "" {
		t.Fatalf("%v", h)
	}
}

func TestEveryDefaultNumber(t *testing.T) {
	want := map[SubjectKind][2]int64{"user": {2500, 3_000_000}, "app_user": {2500, 3_000_000}, "oauth_app": {5000, 2_000_000}, "ip": {600, 100_000}, "ui": {20_000, 0}}
	clk := clock.Fake(t0)
	for k, w := range want {
		e := newEngine(t, clk, newMem(clk), nil)
		s := Subject{Kind: k, ID: "x"}
		if k != "ip" {
			s.Workspace = wsA
		}
		res, err := e.Admit(context.Background(), s, getRoute, 1)
		if err != nil || res.RequestsLimit != w[0] || res.ComplexityLimit != w[1] {
			t.Fatalf("%s: %+v %v", k, res, err)
		}
		if k == "ui" && Headers(res).Get("X-RateLimit-Complexity-Limit") != "" {
			t.Fatal("ui has no complexity bucket")
		}
	}
}

func TestCostCapRejectedBeforeExecutionAndNotCharged(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), nil)
	for _, bad := range []float64{10000.01, 13250, 1e18, -1} {
		res, err := e.Admit(context.Background(), sub(wsA), getRoute, bad)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeCostExceeded || ae.Status != 429 || ae.Retry != 0 {
			t.Fatalf("%v: %v", bad, err)
		}
		if res.RequestsRemaining != 2500 || res.ComplexityRemaining != 3_000_000 {
			t.Fatalf("charged: %+v", res)
		}
	}
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 10000); err != nil {
		t.Fatalf("exactly the cap is allowed: %v", err)
	}
}

func TestRequestsBucketDeniesWithRetryAfterThenRecovers(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {3, 0}} })
	for i := 0; i < 3; i++ {
		if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.Admit(context.Background(), sub(wsA), getRoute, 1)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeRateLimited || ae.Retry != 1200*time.Second {
		t.Fatalf("%v", err)
	}
	if res.RequestsRemaining != 0 {
		t.Fatalf("remaining %d", res.RequestsRemaining)
	}
	clk.Advance(ae.Retry)
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err != nil {
		t.Fatalf("after Retry-After: %v", err)
	}
}

func TestComplexityShadowThenEnforced(t *testing.T) {
	for _, enforce := range []bool{false, true} {
		clk := clock.Fake(t0)
		e := newEngine(t, clk, newMem(clk), func(c *Config) {
			c.Defaults = map[SubjectKind]Limits{"user": {100, 100}}
			c.EnforceComplexity = enforce
		})
		_, err := e.Admit(context.Background(), sub(wsA), getRoute, 90)
		_, err2 := e.Admit(context.Background(), sub(wsA), getRoute, 90)
		if err != nil || (code(err2) == apperr.CodeCostExceeded) != enforce {
			t.Fatalf("enforce=%v: %v %v", enforce, err, err2)
		}
	}
}

func TestDeniedRequestChargesNothing(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) {
		c.Defaults = map[SubjectKind]Limits{"user": {2, 100}}
		c.EnforceComplexity = true
	})
	ctx := context.Background()
	_, _ = e.Admit(ctx, sub(wsA), getRoute, 60)
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 60); code(err) != apperr.CodeCostExceeded {
		t.Fatal(err)
	}
	res, err := e.Admit(ctx, sub(wsA), getRoute, 10)
	if err != nil || res.RequestsRemaining != 0 || res.ComplexityRemaining != 30 {
		t.Fatalf("a denied request left a charge: %+v %v", res, err)
	}
}
